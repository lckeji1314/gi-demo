package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tidwall/gjson"
)

// ================================
// 推送服务公众号二维码（远程获取 + Redis 缓存）
// ================================
// 二维码来自 ShowDoc 官方接口，每次调用都会返回一个全新的 ticket，且 ticket 有过期时间。
// 缓存策略：
//  1. 图片字节缓存在 Redis，前端并发请求只读缓存，不会每次都打到上游；
//  2. 缓存条目带 FetchedAt，超过 pushQrcodeFreshTTL 就该换新。此时先把旧图返回给用户，
//     再异步换新，用户不用等上游 RTT；
//  3. 抓取时会真正请求一次二维码图片做校验，ticket 过期（微信返回 404 / 非图片）就换一个
//     新 ticket 重试，所以写进缓存的二维码一定是当时可用的；
//  4. 上游异常时用旧副本兜底（stale-if-error），并加冷却时间，避免把上游打满。
const (
	pushQrcodeSourceURL  = "https://push.showdoc.com.cn/server/api/wechat/getQrcodeUrl"
	pushQrcodeImageHost  = "mp.weixin.qq.com"
	pushQrcodeCacheKey   = "wechat"
	pushQrcodeFetchSfKey = "push:qrcode:fetch"

	// pushQrcodeEntryTTL Redis 中保留旧副本的最长时间，用于上游异常时兜底。
	pushQrcodeEntryTTL = 72 * time.Hour
	// pushQrcodeFreshTTL 超过该时间就触发换新。微信临时二维码有效期远大于此，留足余量。
	pushQrcodeFreshTTL = 6 * time.Hour
	// pushQrcodeRefreshCooldown 抓取失败后的冷却时间，防止上游异常时被反复重试打满。
	pushQrcodeRefreshCooldown = 60 * time.Second
	// pushQrcodeBrowserMaxAge 浏览器端缓存时间，进一步减少回源。
	pushQrcodeBrowserMaxAge = 1800

	pushQrcodeMaxTicketAttempts = 3
	pushQrcodeFetchTimeout      = 20 * time.Second
	pushQrcodeMaxImageBytes     = 2 << 20 // 2MB，二维码实际只有几十 KB
)

type pushQrcodeEntry struct {
	URL         string    `json:"url"`
	Qrscene     string    `json:"qrscene"`
	ContentType string    `json:"contentType"`
	Image       []byte    `json:"image"`
	FetchedAt   time.Time `json:"fetchedAt"`
}

// valid 可安全用于 nil 接收者，调用方无需先判空。
func (e *pushQrcodeEntry) valid() bool {
	return e != nil && len(e.Image) > 0
}

func (e *pushQrcodeEntry) fresh() bool {
	return e.valid() && time.Since(e.FetchedAt) < pushQrcodeFreshTTL
}

var (
	pushQrcodeCache      = NewRedisJSONCache[string, *pushQrcodeEntry](RedisDBMiscRuntime, "push:qrcode", pushQrcodeEntryTTL)
	pushQrcodeCooldown   = NewRedisJSONCache[string, bool](RedisDBMiscRuntime, "push:qrcode_cooldown", pushQrcodeRefreshCooldown)
	pushQrcodeRefreshing atomic.Bool
)

// pushQrcodeHandler 输出推送服务公众号二维码图片 [GET] /api/system/push-qrcode
// 公开接口：返回的是公众号公开关注二维码，不含任何用户数据，因此不做鉴权，
// 这样 <img>/<a-image> 这类浏览器原生请求无需携带 Bearer 头也能加载。
func pushQrcodeHandler(w http.ResponseWriter, r *http.Request) {
	entry := getCachedPushQrcode()

	// 缓存新鲜，直接给图。绝大多数请求走这条路径。
	if entry.fresh() {
		writePushQrcodeImage(w, entry)
		return
	}

	// 有旧副本：先返回给用户，再后台换新，避免这次请求阻塞在上游。
	if entry.valid() {
		writePushQrcodeImage(w, entry)
		triggerAsyncPushQrcodeRefresh()
		return
	}

	// 完全没有可用副本，只能同步抓一次。
	fetched, err := refreshPushQrcode(r.Context())
	if err != nil || !fetched.valid() {
		sendUpstreamError(w, err, "二维码获取失败，请稍后重试", http.StatusServiceUnavailable)
		return
	}
	writePushQrcodeImage(w, fetched)
}

func writePushQrcodeImage(w http.ResponseWriter, entry *pushQrcodeEntry) {
	contentType := entry.ContentType
	if contentType == "" {
		contentType = "image/jpeg"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(entry.Image)))
	// 公众号二维码是公开内容，允许浏览器缓存。
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(pushQrcodeBrowserMaxAge))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.Image)
}

func getCachedPushQrcode() *pushQrcodeEntry {
	item := pushQrcodeCache.Get(pushQrcodeCacheKey)
	if item == nil {
		return nil
	}
	if entry := item.Value(); entry.valid() {
		return entry
	}
	return nil
}

// triggerAsyncPushQrcodeRefresh 后台换新。CAS 保证同一时刻只有一个刷新协程，
// 避免旧副本过期后的请求洪峰创建大量 goroutine。
func triggerAsyncPushQrcodeRefresh() {
	if !pushQrcodeRefreshing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer pushQrcodeRefreshing.Store(false)
		ctx, finishDiagnostics := withUpstreamDiagnostics(context.Background())
		defer finishDiagnostics()
		if _, err := refreshPushQrcode(ctx); err != nil {
			logUpstreamFailure(ctx, "showdoc.qrcode", err, "")
		}
	}()
}

// refreshPushQrcode 抓取并写入缓存。singleflight 保证缓存失效瞬间的并发请求只回源一次。
func refreshPushQrcode(ctx context.Context) (*pushQrcodeEntry, error) {
	v, err, _ := globalSfg.Do(pushQrcodeFetchSfKey, func() (interface{}, error) {
		// 双重检查：等待期间可能已有其他请求刷新完成。
		if entry := getCachedPushQrcode(); entry.fresh() {
			return entry, nil
		}
		if pushQrcodeCooldown.Has(pushQrcodeCacheKey) {
			return nil, errors.New("上游二维码接口刷新失败冷却中")
		}

		// 不继承调用方的取消信号：leader 请求断开不应连带让其他等待者失败。
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushQrcodeFetchTimeout)
		defer cancel()

		entry, fetchErr := fetchPushQrcode(fetchCtx)
		if fetchErr != nil {
			pushQrcodeCooldown.Set(pushQrcodeCacheKey, true, CacheDefaultTTL)
			return nil, fetchErr
		}
		pushQrcodeCache.Set(pushQrcodeCacheKey, entry, CacheDefaultTTL)
		pushQrcodeCooldown.Delete(pushQrcodeCacheKey)
		return entry, nil
	})
	if err != nil {
		return nil, err
	}
	entry, ok := v.(*pushQrcodeEntry)
	if !ok {
		return nil, fmt.Errorf("push qrcode cache returned unexpected type %T", v)
	}
	return entry, nil
}

// fetchPushQrcode 取 ticket 并校验图片可用。ticket 过期就换一个新的重试。
func fetchPushQrcode(ctx context.Context) (*pushQrcodeEntry, error) {
	lastErr := errors.New("未知错误")
	for attempt := 1; attempt <= pushQrcodeMaxTicketAttempts; attempt++ {
		qrURL, qrscene, err := fetchPushQrcodeTicket(ctx)
		if err != nil {
			lastErr = err
			logUpstreamFailure(ctx, "showdoc.qrcode", err, "")
			continue
		}

		image, contentType, err := downloadPushQrcodeImage(ctx, qrURL)
		if err != nil {
			// ticket 过期或被微信拒绝，上游下次调用会给新 ticket，直接重试。
			lastErr = err
			logUpstreamFailure(ctx, "showdoc.qrcode", err, "")
			continue
		}

		return &pushQrcodeEntry{
			URL:         qrURL,
			Qrscene:     qrscene,
			ContentType: contentType,
			Image:       image,
			FetchedAt:   time.Now(),
		}, nil
	}
	return nil, fmt.Errorf("获取推送二维码失败: %w", lastErr)
}

func fetchPushQrcodeTicket(ctx context.Context) (qrURL string, qrscene string, err error) {
	body, err := CallExternalAPIRaw(ctx, http.MethodGet, pushQrcodeSourceURL, nil, nil)
	if err != nil {
		return "", "", fmt.Errorf("请求二维码接口失败: %w", err)
	}

	parsed := gjson.ParseBytes(body)
	if code := parsed.Get("error_code"); code.Exists() && code.Int() != 0 {
		return "", "", fmt.Errorf("%s", upstreamMessageFromRaw(string(body), "二维码获取失败，请稍后重试"))
	}

	qrURL = strings.TrimSpace(parsed.Get("data.url").String())
	if qrURL == "" {
		return "", "", errors.New("二维码接口未返回 url")
	}
	// 上游返回的地址会被本服务直接请求，限定 scheme 与域名，避免被上游数据牵着做 SSRF。
	parsedURL, parseErr := url.Parse(qrURL)
	if parseErr != nil || parsedURL.Scheme != "https" || parsedURL.Hostname() != pushQrcodeImageHost {
		return "", "", fmt.Errorf("二维码接口返回的 url 非法")
	}

	return qrURL, strings.TrimSpace(parsed.Get("data.qrscene").String()), nil
}

// downloadPushQrcodeImage 下载二维码图片，同时充当 ticket 有效性校验：
// 微信对过期 / 无效 ticket 返回 404 且 body 为空。
func downloadPushQrcodeImage(ctx context.Context, imageURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("构建二维码图片请求失败: %w", err)
	}

	resp, err := globalHttpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("下载二维码图片失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("二维码已失效，微信返回状态码 %d", resp.StatusCode)
	}

	contentType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", fmt.Errorf("二维码响应不是图片: content-type=%q", contentType)
	}

	image, err := io.ReadAll(io.LimitReader(resp.Body, pushQrcodeMaxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取二维码图片失败: %w", err)
	}
	if len(image) == 0 {
		return nil, "", errors.New("二维码图片内容为空")
	}
	if len(image) > pushQrcodeMaxImageBytes {
		return nil, "", fmt.Errorf("二维码图片超过大小上限 %d 字节", pushQrcodeMaxImageBytes)
	}

	// 微信实际返回 image/jpg，这不是标准 MIME，统一成 image/jpeg。
	if contentType == "image/jpg" {
		contentType = "image/jpeg"
	}
	return image, contentType, nil
}
