package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/joho/godotenv"
	"github.com/klauspost/compress/gzhttp"
)

// ================================
// 全局变量
// ================================

// wrap converts any http.Handler to http.HandlerFunc for chi's .Get/.Post/.Delete API compatibility
func wrap(h http.Handler) http.HandlerFunc {
	return h.ServeHTTP
}

// ================================
// App 应用结构体（依赖注入）
// ================================

// App 将所有依赖项封装为结构体，消除包级全局变量，支持单测和多实例扩展。
type App struct {
	Router      *chi.Mux
	AuthService *AuthService
}

// setupRoutes 将所有 API 路由挂载到 app.Router，方法内部直接使用 a.AuthService。
func (a *App) setupRoutes() {
	a.Router.Route("/api", func(api chi.Router) {
		// 接单商城初始化接口（无需登录）
		api.Get("/shop/init", initshopHandler)
		// 接单商城商品列表接口（需域名校验）
		api.Post("/shop/list", listshopHandler)
		// 商城查课接口
		api.Post("/shop/check", mallCheckCourseHandler)
		// 商城下单接口
		api.Post("/shop/create", mallCreateOrderHandler)
		// 商城订单查询接口
		api.Post("/shop/query", mallQueryOrderHandler)
		// 商城支付接口
		api.Post("/shop/pay/get-url", mallPayGetUrlHandler)
		api.Post("/shop/pay/poll", mallPollOrderHandler)
		api.Get("/shop/pay/notify", mallPayNotifyHandler)
		// 商城订单更新和补单接口
		api.Post("/shop/update-progress", mallUpdateProgressHandler)
		api.Post("/shop/fix", mallRefreshOrderHandler)

		// 文件上传
		api.Post("/upload/icon", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(uploadIconHandler)))))
		api.Post("/upload/presign", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(uploadPresignHandler))))

		// ============================================================
		// 数据统计路由
		// ============================================================
		api.Get("/statistics/orders", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getStatisticsHandler))))

		// ============================================================
		// 字典相关路由
		// ============================================================
		api.Route("/common/dict", func(sub chi.Router) {
			sub.Get("/getDictData", getDictDataHandler)
		})

		// ============================================================
		// 系统配置路由
		// ============================================================
		// 推送服务公众号二维码（远程获取 + Redis 缓存，公开接口供 <img> 直接加载）
		api.Get("/system/push-qrcode", wrap(http.HandlerFunc(pushQrcodeHandler)))

		api.Route("/system/config", func(sub chi.Router) {
			sub.Get("/public", wrap(http.HandlerFunc(getPublicCustomAssetsHandler)))
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getConfigListHandler)))))
			sub.Post("/updateBatch", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateConfigBatchHandler)))))
			// S3 存储桶状态与连通性检测（上传管理）
			sub.Get("/s3/status", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(s3ConfigStatusHandler)))))
			sub.Post("/s3/test", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(s3TestHandler)))))
		})

		// ============================================================
		// 充值日志路由
		// ============================================================
		api.Route("/system/recharge-log", func(sub chi.Router) {
			sub.Get("/", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getRechargeLogListHandler)))))
			sub.Post("/callback", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(manualRechargeCallbackHandler)))))
		})

		// ============================================================
		// 运动平台配置路由
		// ============================================================
		api.Route("/system/config/sports", func(sub chi.Router) {
			sub.Get("/", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getSportsConfigHandler))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(saveSportsConfigHandler)))))
		})

		// ============================================================
		// 密价配置路由
		// ============================================================
		api.Route("/system/pledge/config", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getPledgeConfigListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addPledgeConfigHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updatePledgeConfigHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deletePledgeConfigHandler)))))
			sub.Get("/fenlei/options", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getFenleiOptionsHandler)))))
		})

		// ============================================================
		// 密价订单路由
		// ============================================================
		api.Route("/system/pledge/order", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getPledgeOrderListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addPledgeOrderHandler)))))
			sub.Post("/add-single", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addPledgeSingleOrderHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deletePledgeOrderHandler)))))
		})

		// ============================================================
		// 用户端 - 密价路由（需登录，无需管理员权限）
		// ============================================================
		api.Route("/pledge/class", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getPledgeClassListHandler))))
			sub.Post("/pledge", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addPledgeClassHandler))))
			sub.Post("/purchase", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(purchasePledgeClassHandler))))
		})

		// ============================================================
		// 商城配置路由
		// ============================================================
		api.Route("/mall", func(sub chi.Router) {
			sub.Get("/config/get", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(mallConfigGetHandler))))
			sub.Post("/config/save", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(mallConfigSaveHandler))))
			sub.Get("/user_class/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userClassListHandler))))
			sub.Post("/user_class/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userClassAddHandler))))
			sub.Post("/user_class/update", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userClassUpdateHandler))))
			sub.Post("/user_class/delete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userClassDeleteHandler))))
			sub.Get("/unpaid_order/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(unpaidOrderListHandler))))
			sub.Post("/unpaid_order/audit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(unpaidOrderAuditHandler))))
			sub.Post("/unpaid_order/delete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(unpaidOrderDeleteHandler))))
		})

		// ============================================================
		// 用户图库路由
		// ============================================================
		api.Route("/gallery", func(sub chi.Router) {
			sub.Post("/upload", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(uploadGalleryImageHandler))))
			sub.Post("/uploadAvatar", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(uploadAvatarHandler))))
			sub.Post("/upload/complete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(completeGalleryUploadHandler))))
			sub.Post("/uploadAvatar/complete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(completeAvatarUploadHandler))))
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserGalleryHandler))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(deleteUserGalleryImageHandler))))
		})

		// ============================================================
		// 聊天图片上传路由
		// ============================================================
		api.Route("/chat", func(sub chi.Router) {
			sub.Post("/uploadImage", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(uploadChatImageHandler))))
			sub.Post("/uploadFile", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(uploadChatFileHandler))))
		})

		// ============================================================
		// COP 打卡项目配置路由
		// ============================================================
		api.Route("/system/config/cop", func(sub chi.Router) {
			sub.Get("/", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getCopAdminConfigHandler)))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(saveCopConfigHandler)))))
		})

		// ============================================================
		// COP 打卡订单路由
		// ============================================================
		api.Route("/cop_order", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopOrderListHandler))))
			sub.Get("/getNotice", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopNoticeHandler))))
			sub.Post("/updataOrder", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateCopOrderHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addCopOrderHandler))))
			sub.Post("/edit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editCopOrderHandler))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(deleteCopOrderHandler))))
			sub.Post("/changeStatus", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(changeCopStatusHandler))))
			sub.Post("/nowCheck", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(nowCheckCopHandler))))
			sub.Get("/getLog", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopLogHandler))))
			sub.Post("/getPhoneInfo", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopPhoneInfoHandler))))
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopUserConfigHandler))))
			sub.Post("/getSchoolList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopSchoolListHandler))))
			sub.Post("/searchPoi", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(searchCopPoiHandler))))
			sub.Post("/buPapers", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(buPapersCopHandler))))
			sub.Get("/getAsyncTask", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopAsyncTaskHandler))))
			sub.Post("/bindWx", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(bindCopWxHandler))))
			sub.Post("/getWxPush", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopWxPushHandler))))
			sub.Post("/useShowDoc", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(useCopShowDocHandler))))
			sub.Get("/getCommentList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCopCommentListHandler))))
			sub.Post("/addComment", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addCopCommentHandler))))
			sub.Post("/querySourceOrder", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(queryCopSourceOrderHandler))))
			sub.Post("/batchOperation", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchCopOperationHandler))))
		})

		// ============================================================
		// 闪电运动订单路由
		// ============================================================
		api.Route("/lightning_order", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLightningConfigHandler))))
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLightningOrderListHandler))))
			sub.Post("/get_user_by_password", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserByPasswordHandler))))
			sub.Post("/get_user_by_code", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserBycodeHandler))))
			sub.Post("/update_plan", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateRunRuleHandler))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addLightningOrderHandler))))
			sub.Get("/log", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLightningOrderLogHandler))))
			sub.Post("/change_task_time", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(changeTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(delaytaskHandler))))
			sub.Post("/change_status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(changestatusHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundHandler))))
			sub.Post("/add_ticket", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addlightningticketHandler))))
			sub.Post("/send_code", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(sendlightningcodeHandler))))
		})

		// ============================================================
		// 鲸鱼运动统一路由
		// ============================================================
		api.Route("/whale", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleConfigHandler))))
			sub.Get("/choice/const", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(whaleChoiceConstHandler))))
			sub.Get("/order/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleOrderListHandler))))
			sub.Post("/order/add_ticket", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addWhaleTicketHandler))))
			sub.Post("/change_status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(changewhaleStatusHandler))))
			sub.Post("/sync_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(syncWhaleOrderHandler))))
		})

		// ============================================================
		// 鲸鱼乐跑路由
		// ============================================================
		api.Route("/whale/bdlp", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLepaoUserInfoHandler))))
			sub.Post("/get_zone", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLepaoZoneHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updaterunruleLepaoZoneHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(handleBdlpOrderAdd))))
			sub.Post("/check_record", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(checkLepaoRecordHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLepaoTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editLepaoTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendLepaoTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getLepaoOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhalelepaoOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayLepaoTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleOrderHandler))))
		})

		// ============================================================
		// 鲸鱼Keep路由
		// ============================================================
		api.Route("/whale/keep", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleKeepUserInfoHandler))))
			sub.Post("/send_code", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(sendWhaleKeepCodeHandler))))
			sub.Post("/get_user_info_by_code", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleKeepUserInfoByCodeHandler))))
			sub.Post("/get_zone", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKeepZoneHandler))))
			sub.Post("/search_tip", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(keepSearchTipHandler))))
			sub.Post("/zone/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addKeepZoneHandler))))
			sub.Post("/zone/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKeepZoneDetailHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addKeepOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKeepTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editKeepTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendKeepTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKeepOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleKeepOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayKeepTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleKeepOrderHandler))))
		})

		// ============================================================
		// 鲸鱼宥马路由
		// ============================================================
		api.Route("/whale/ymty", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYmtyUserInfoHandler))))
			sub.Post("/get_captcha", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYmtyCaptchaHandler))))
			sub.Post("/get_user_info_by_captcha", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYmtyUserInfoByCaptchaHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updaterunruymtyZoneHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addYmtyOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYmtyTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editYmtyTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendYmtyTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYmtyOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleYmtyOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayYmtyTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleYmtyOrderHandler))))
		})

		// ============================================================
		// 鲸鱼云运动路由
		// ============================================================
		api.Route("/whale/yyd", func(sub chi.Router) {
			sub.Post("/search_school", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYydschoolHandler))))
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYydUserInfoHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updaterunruleYydZoneHandler))))
			sub.Post("/check_record", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(checkYydRecordHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addYydOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYydTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editYydTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendYydTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYydOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleYydOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayYydTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleYydOrderHandler))))
		})

		api.Route("/whale/gd", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleGdUserInfoHandler))))
			sub.Post("/get_zone", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getGdZoneHandler))))
			sub.Post("/search_tip", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(gdSearchTipHandler))))
			sub.Post("/zone/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addGdZoneHandler))))
			sub.Post("/zone/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getGdZoneDetailHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addGdOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getGdTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editGdTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendGdTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getGdOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleGdOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayGdTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleGdOrderHandler))))
		})
		// ============================================================
		// 鲸鱼悦跑世界路由
		// ============================================================
		api.Route("/whale/ypsj", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYpsjUserInfoHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updaterunruleYpsjHandler))))
			sub.Post("/get_zone", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYpsjZoneHandler))))
			sub.Post("/search_tip", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(ypsjSearchTipHandler))))
			sub.Post("/zone/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addYpsjZoneHandler))))
			sub.Post("/zone/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYpsjZoneDetailHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addYpsjOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYpsjTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editYpsjTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendYpsjTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYpsjOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleYpsjOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayYpsjTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleYpsjOrderHandler))))
		})

		// ============================================================
		// 鲸鱼小步点路由
		// ============================================================
		api.Route("/whale/xbd", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleXbdUserInfoHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updaterunruleXbdHandler))))
			sub.Post("/get_zone", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getXbdZoneHandler))))
			sub.Post("/search_tip", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(xbdSearchTipHandler))))
			sub.Post("/zone/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addXbdZoneHandler))))
			sub.Post("/zone/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getXbdZoneDetailHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addXbdOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getXbdTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editXbdTaskTimeHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(extendXbdTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getXbdOrdercntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleXbdOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayXbdTaskHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleXbdOrderHandler))))
		})

		// ============================================================
		// 鲸鱼闪动校园路由
		// ============================================================
		api.Route("/whale/sdxy", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleSdxyUserInfoHandler))))
			sub.Post("/update_run_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateWhaleSdxyRunRuleHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addWhaleSdxyOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleSdxyTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleSdxyTaskHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(delayWhaleSdxyTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleSdxyOrderCntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleSdxyOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayWhaleSdxyHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleSdxyHandler))))
		})

		// ============================================================
		// 鲸鱼运动世界校园路由
		// ============================================================
		api.Route("/whale/ydsjxy", func(sub chi.Router) {
			sub.Post("/get_user_info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYdsjxyUserInfoHandler))))
			sub.Post("/check_record", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(checkWhaleYdsjxyRecordHandler))))
			sub.Post("/get_gt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYdsjxyGTHandler))))
			sub.Post("/get_user_info_by_gt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(submitWhaleYdsjxyGTHandler))))
			sub.Get("/get_user_info_by_gt_result", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(pollWhaleYdsjxyGTHandler))))
			sub.Post("/add_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addWhaleYdsjxyOrderHandler))))
			sub.Get("/task_detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYdsjxyTaskDetailHandler))))
			sub.Post("/edit_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleYdsjxyTaskHandler))))
			sub.Post("/delay_task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(delayWhaleYdsjxyTaskHandler))))
			sub.Post("/get_order_cnt", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getWhaleYdsjxyOrderCntHandler))))
			sub.Post("/edit_order", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editWhaleYdsjxyOrderHandler))))
			sub.Post("/fast_delay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(fastDelayWhaleYdsjxyHandler))))
			sub.Post("/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundWhaleYdsjxyHandler))))
		})
		// ============================================================
		// 雷电运动订单路由
		// ============================================================
		api.Route("/thunder", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getThunderConfigHandler))))
			sub.Get("/order/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getThunderOrderListHandler))))
			sub.Post("/get_rule", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getThunderRuleHandler))))
			sub.Post("/order/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addThunderOrderHandler))))
			sub.Post("/order/logs", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(logsThunderOrderHandler))))
			sub.Post("/order/edit_time", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(edittimeThunderOrderHandler))))
			sub.Post("/order/batch_edit_time", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchedittimeThunderOrderHandler))))
			sub.Post("/order/auth_link", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(authlinkThunderOrderHandler))))
			sub.Post("/order/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundThunderOrderHandler))))
		})

		// ============================================================
		// 论文服务配置路由
		// ============================================================
		api.Route("/system/config/paper", func(sub chi.Router) {
			sub.Get("/", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getPaperConfigHandler))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(savePaperConfigHandler)))))
		})

		// 优优价格配置路由
		api.Route("/system/config/youyou", func(sub chi.Router) {
			sub.Get("/", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYouyouConfigHandler))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(saveYouyouConfigHandler)))))
		})

		// 优优用户端路由组(模块逐步填充)
		api.Route("/youyou", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getYouyouRuntimeConfigHandler))))

			// 论文生成
			sub.Post("/paper/titles", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperTitlesHandler))))
			sub.Post("/paper/outline", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperOutlineHandler))))
			sub.Post("/paper/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperGenerateHandler))))
			sub.Get("/paper/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperStatusHandler))))
			sub.Get("/paper/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperDownloadHandler))))
			sub.Post("/paper/parse-proposal", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperParseProposalHandler))))
			sub.Get("/paper/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperListHandler))))
			// 论文管理：任务书/开题 事后付费补生成 + 状态轮询
			sub.Post("/paper-management/{taskId}/generate-taskbook", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperTaskbookGenerateHandler))))
			sub.Post("/paper-management/{taskId}/generate-proposal", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperProposalGenerateHandler))))
			sub.Get("/paper-management/{taskId}/taskbook-status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperTaskbookStatusHandler))))
			sub.Get("/paper-management/{taskId}/proposal-status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPaperProposalStatusHandler))))

			// 智能降重
			sub.Post("/dedup/text", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteTextHandler))))
			sub.Post("/dedup/document", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteDocumentHandler))))
			sub.Get("/dedup/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteStatusHandler))))
			sub.Get("/dedup/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteDownloadHandler))))
			sub.Get("/dedup/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouRewriteHistoryHandler))))

			// 润色
			sub.Post("/polish/text", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishTextHandler))))
			sub.Post("/polish/document", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishDocumentHandler))))
			sub.Get("/polish/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishStatusHandler))))
			sub.Get("/polish/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPolishDownloadHandler))))

			// 任务书
			sub.Post("/taskbook/generate-by-title", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookByTitleHandler))))
			sub.Post("/taskbook/generate-by-file", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookByFileHandler))))
			sub.Get("/taskbook/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookStatusHandler))))
			sub.Get("/taskbook/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookDownloadHandler))))
			sub.Get("/taskbook/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookHistoryHandler))))
			sub.Delete("/taskbook/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTaskbookDeleteHandler))))

			// 开题报告
			sub.Post("/proposal/generate-by-title", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalByTitleHandler))))
			sub.Post("/proposal/generate-by-file", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalByFileHandler))))
			sub.Get("/proposal/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalStatusHandler))))
			sub.Get("/proposal/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalDownloadHandler))))
			sub.Get("/proposal/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalHistoryHandler))))
			sub.Delete("/proposal/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouProposalDeleteHandler))))

			// 实习系列(日志/周志/报告)
			sub.Post("/internship/log/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogGenerateHandler))))
			sub.Get("/internship/log/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogStatusHandler))))
			sub.Get("/internship/log/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogDownloadHandler))))
			sub.Get("/internship/log/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipLogHistoryHandler))))
			sub.Post("/internship/weekly/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyGenerateHandler))))
			sub.Get("/internship/weekly/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyStatusHandler))))
			sub.Get("/internship/weekly/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyDownloadHandler))))
			sub.Get("/internship/weekly/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipWeeklyHistoryHandler))))
			sub.Post("/internship/report/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportGenerateHandler))))
			sub.Get("/internship/report/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportStatusHandler))))
			sub.Get("/internship/report/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportDownloadHandler))))
			sub.Get("/internship/report/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouInternshipReportHistoryHandler))))

			// 论文排版
			sub.Post("/format/submit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatSubmitHandler))))
			sub.Get("/format/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatStatusHandler))))
			sub.Get("/format/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatDownloadHandler))))
			sub.Get("/format/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatHistoryHandler))))
			sub.Delete("/format/task/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouFormatDeleteHandler))))

			// 文献综述(含失败自动退款)
			sub.Post("/literature/keywords", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureKeywordsHandler))))
			sub.Post("/literature/search", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureSearchHandler))))
			sub.Post("/literature/search-english", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureSearchEnglishHandler))))
			sub.Post("/literature/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureGenerateHandler))))
			sub.Get("/literature/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureStatusHandler))))
			sub.Get("/literature/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureDownloadHandler))))
			sub.Get("/literature/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureHistoryHandler))))
			sub.Delete("/literature/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouLiteratureDeleteHandler))))

			// 答辩PPT(charge 在 generate 步,含失败自动退款)
			sub.Get("/ppt/templates", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptTemplatesHandler))))
			sub.Post("/ppt/upload", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptUploadHandler))))
			sub.Post("/ppt/update-outline", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptUpdateOutlineHandler))))
			sub.Post("/ppt/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptGenerateHandler))))
			sub.Get("/ppt/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptStatusHandler))))
			sub.Post("/ppt/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptDownloadHandler))))
			sub.Get("/ppt/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouPptHistoryHandler))))

			// 毕业设计：本地草稿与订单归属，生成能力由优优提供。
			sub.Post("/gradproject/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationConfigHandler))))
			sub.Post("/gradproject/description", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationDescriptionHandler))))
			sub.Post("/gradproject/outline/get", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationOutlineGetHandler))))
			sub.Post("/gradproject/outline/save", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationOutlineSaveHandler))))
			sub.Post("/gradproject/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationGenerateHandler))))
			sub.Get("/gradproject/status/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationStatusHandler))))
			sub.Get("/gradproject/history", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationHistoryHandler))))
			sub.Get("/gradproject/case", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationCaseHandler))))
			sub.Get("/gradproject/case/page", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationCasePageHandler))))
			sub.Get("/gradproject/download/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationDownloadHandler))))
			sub.Get("/gradproject/paper/{taskId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouGraduationPaperHandler))))

			// 模板管理(无计费)
			sub.Get("/templates/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateListHandler))))
			sub.Post("/templates/create", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateCreateHandler))))
			sub.Put("/templates/{id}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateUpdateHandler))))
			sub.Delete("/templates/{id}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateDeleteHandler))))
			sub.Post("/templates/{id}/upload-cover", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateUploadCoverHandler))))
			sub.Delete("/templates/{id}/cover", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateDeleteCoverHandler))))
			sub.Post("/templates/{id}/parse-format", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(youyouTemplateParseFormatHandler))))
		})

		// ============================================================
		// 智文论文相关路由
		// ============================================================
		api.Route("/paper", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getZhiwenConfigHandler))))
			sub.Get("/orders", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperOrderListHandler))))
			sub.Post("/orders", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperOrderCreateHandler))))
			sub.Get("/orders/download", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperDownloadHandler))))
			sub.Get("/orders/outline", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperOrderOutlineHandler))))
			sub.Post("/orders/generate-task", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperGenerateTaskHandler))))
			sub.Post("/orders/generate-proposal", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperGenerateProposalHandler))))
			sub.Post("/titles/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperGenerateTitleHandler))))
			sub.Post("/outline/generate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperGenerateOutlineHandler))))
			sub.Get("/outline/status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperOutlineStatusHandler))))
			sub.Get("/templates", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperTemplateListHandler))))
			sub.Post("/templates", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperTemplateAddHandler))))
			sub.Post("/templates/upload", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperTemplateUploadHandler))))
			sub.Post("/dedup/count-words", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperDedupCountHandler))))
			sub.Post("/dedup/file", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperDedupFileHandler))))
			sub.Post("/dedup/text-rewrite", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperDedupRewriteHandler))))
			sub.Post("/dedup/text-aigc", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperDedupAigcHandler))))
			sub.Post("/para-edit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(paperParaEditHandler))))
		})

		// 插件管理路由
		// ============================================================
		api.Route("/system/plugin", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getPluginListHandler)))))
			sub.Get("/download/{fileName}", servePluginDownload)
			sub.Post("/upload", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(uploadPluginHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updatePluginHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deletePluginHandler)))))
		})

		api.Route("/extras/plugins", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getAvailablePluginListHandler))))
			sub.Get("/download/{fileName}", servePluginDownload)
		})

		// ============================================================
		// 用户相关路由
		// ============================================================
		api.Route("/user", func(sub chi.Router) {
			sub.Post("/login", a.AuthService.LoginHandler)
			sub.Get("/login/captcha-required", loginCaptchaRequiredHandler)
			sub.Post("/refresh", a.AuthService.RefreshTokenHandler)
			sub.Get("/passkey/status", passkeyStatusHandler)
			// Passkey 发现式登录：options/verify 不需要已有 JWT；注册、列表、改名和撤销需要登录态。
			sub.Post("/passkey/auth/options", passkeyLoginOptionsHandler)
			sub.Post("/passkey/auth/verify", passkeyLoginVerifyHandler(a.AuthService))
			sub.Post("/passkey/register/options", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(passkeyRegisterOptionsHandler))))
			sub.Post("/passkey/register/verify", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(passkeyRegisterVerifyHandler))))
			sub.Get("/passkey/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(passkeyListHandler))))
			sub.Post("/passkey/rename", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(passkeyRenameHandler))))
			sub.Post("/passkey/revoke", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(passkeyRevokeHandler))))
			sub.Post("/register", registerHandlerPuzzle)
			sub.Get("/puzzle-captcha/new", puzzleCaptchaNewHandler)
			sub.Post("/puzzle-captcha/verify", puzzleCaptchaVerifyHandler)
			sub.Post("/forgotPassword/send", sendForgotPasswordCodeHandler)
			sub.Post("/forgotPassword/reset", resetPasswordByCodeHandler)
			sub.Get("/getUserInfo", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserInfoHandler))))
			sub.Get("/getUserProfile", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserProfileHandler))))
			sub.Post("/updateProfile", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateProfileHandler))))
			sub.Post("/updatePassword", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateUserPasswordHandler))))
			sub.Post("/updateUsername", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateUsernameHandler))))
			sub.Post("/init2FA", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(init2FAHandler))))
			sub.Post("/verify2FA", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(verify2FAHandler))))
			sub.Post("/verifyAndUpdate", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(verifyAndUpdateHandler))))
			sub.Post("/disable2FA", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(disable2FAHandler))))
			sub.Post("/verify2FACode", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(verify2FACodeHandler))))
			sub.Post("/toggleKey", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(toggleKeyHandler))))
			sub.Post("/updateIpWhitelist", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateIpWhitelistHandler))))
			sub.Get("/getUserRoutes", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserRoutesHandler))))
			// 登录设备/会话管理：列表、注销指定设备、一键注销其它设备
			sub.Get("/sessions", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(sessionListHandler))))
			sub.Post("/sessions/revoke", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(sessionRevokeHandler))))
			sub.Post("/sessions/revoke-others", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(sessionRevokeOthersHandler))))
			sub.Post("/logout", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(a.AuthService.LogoutHandler))))
		})

		// ============================================================
		// 杀手运动订单路由
		// ============================================================
		api.Route("/xingtu", func(sub chi.Router) {
			sub.Use(a.AuthService.AuthMiddleware())
			registerXingtuRoutes(sub)
		})
		api.Route("/juzi", func(sub chi.Router) {
			sub.Use(a.AuthService.AuthMiddleware())
			sub.Use(jzRequestDeadline)
			registerJuziRoutes(sub)
		})
		api.Route("/campus-sports/pojie", func(sub chi.Router) {
			sub.Use(a.AuthService.AuthMiddleware())
			registerPojieRoutes(sub)
			sub.Get("/tickets", pjTicketsHandler)
			sub.Get("/ticket/detail", pjTicketDetailHandler)
			sub.Post("/ticket/add", pjTicketAddHandler)
			sub.Post("/ticket/reply", pjTicketReplyHandler)
		})
		api.Route("/killer_sports", func(sub chi.Router) {
			sub.Get("/config", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKillerSportsConfigHandler))))
			sub.Get("/order/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKillerOrderListHandler))))
			sub.Get("/query_price", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(queryKillerPriceHandler))))
			sub.Post("/order/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addKillerOrderHandler))))
			sub.Post("/order/edit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editKillerOrderHandler))))
			sub.Post("/order/refund", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refundYdsjOrderHandler))))
			sub.Post("/order/sync", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(killerSyncOrderHandler))))
			sub.Get("/order/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getKillerOrderDetailHandler))))
			sub.Post("/order/status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(killerBatchStatusHandler))))
		})

		// ============================================================
		// 公告列表
		// ============================================================
		api.Route("/notice", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getNoticeListHandler))))
		})

		// ============================================================
		// 在线充值路由
		// ============================================================
		api.Route("/recharge", func(sub chi.Router) {
			sub.Get("/info", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(rechargeInfoHandler))))
			sub.Post("/submit", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(rechargeSubmitHandler))))
			sub.Get("/status", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(rechargeStatusHandler))))
			sub.Get("/orders", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(rechargeOrdersHandler))))
			sub.Post("/repair", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(rechargeRepairHandler))))
			sub.Get("/bonus-rules", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getBonusRulesHandler))))
			sub.Get("/notify", http.HandlerFunc(rechargeNotifyHandler))
			sub.Post("/notify", http.HandlerFunc(rechargeNotifyHandler))
		})

		// ============================================================
		// 后台公告管理路由
		// ============================================================
		api.Route("/system/notice", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getAdminNoticeListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addNoticeHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateNoticeHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteNoticeHandler)))))
		})

		// ============================================================
		// 菜单管理路由
		// ============================================================
		api.Route("/system/menu", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getMenuListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addMenuHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateMenuHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteMenuHandler)))))
		})

		// ============================================================
		// 等级配置路由
		// ============================================================
		api.Route("/system/grade", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getGradeListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addGradeHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateGradeHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteGradeHandler)))))
		})

		// ============================================================
		// 用户管理路由
		// ============================================================
		api.Route("/agent/user", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getUserListHandler))))
			sub.Get("/getDetail", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getUserDetailHandler)))))
			sub.Get("/getgradeList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getGradeListForUsersHandler))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addUserHandler))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateUserHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteUserHandler)))))
			sub.Post("/recharge", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(agentRechargeHandler))))
			sub.Post("/upgrade", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(agentUpgradeHandler))))
			sub.Get("/kuahu/check", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(kuahuPermissionCheckHandler))))
			sub.Post("/kuahu/recharge", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(kuahuRechargeHandler))))
		})

		// ============================================================
		// 接口管理路由
		// ============================================================
		api.Route("/system/interface", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getInterfaceListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addInterfaceHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateInterfaceHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteInterfaceHandler)))))
		})

		// ============================================================
		// 任务监控配置路由
		// ============================================================
		api.Route("/system/sync-task", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(GetSyncTaskListHandler)))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(SaveSyncTaskHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(DeleteSyncTaskHandler)))))
		})

		// ============================================================
		// 同步日志流路由
		// ============================================================
		api.Route("/sync/log", func(sub chi.Router) {
			sub.Get("/stream", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(sseLogStreamHandler)))))
			sub.Get("/search", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(logSearchHandler)))))
		})

		// ============================================================
		// 定时任务配置路由（复用 lc_study_sync_task，interface_id=0 表示纯定时任务）
		// ============================================================
		api.Route("/system/cron-task", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(GetCronTaskListHandler)))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(SaveCronTaskHandler)))))
			sub.Post("/reset-state", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(ResetCronTaskStateHandler)))))
		})

		// ============================================================
		// 模板驱动接口路由
		// ============================================================
		api.Route("/system/wk/tpl", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getTplListHandler)))))
			sub.Post("/save", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(saveTplHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteTplHandler)))))
			sub.Post("/dryrun", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(dryRunTplHandler)))))
		})

		// ============================================================
		// 同步兼容路由
		// ============================================================
		api.Route("/system/class", func(sub chi.Router) {
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(getClassListHandler)))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addClassHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateClassHandler)))))
			sub.Post("/quickUpdate", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(quickUpdateClassHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteClassHandler)))))
			sub.Post("/toggleFields", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(toggleClassFieldsHandler)))))
		})

		// ============================================================
		// 学习分类接口
		// ============================================================
		api.Route("/system/category", func(sub chi.Router) {
			// 分类列表供登录用户的下单、筛选页面使用。
			sub.Get("/getList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getCategoryListHandler))))
			sub.Post("/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(addCategoryHandler)))))
			sub.Post("/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateCategoryHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(deleteCategoryHandler)))))
		})

		// ============================================================
		// 系统日志路由
		// ============================================================
		api.Route("/extras/logs", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getSystemLogsHandler))))
		})

		// ============================================================
		// 近期上新路由
		// ============================================================
		api.Route("/extras/recent-updates", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getRecentUpdatesHandler))))
		})

		// ============================================================
		// 价格说明路由
		// ============================================================
		api.Route("/extras/price-description", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getPriceDescriptionHandler))))
		})

		// ============================================================
		// 工单路由
		// ============================================================
		api.Route("/extras/tickets", func(sub chi.Router) {
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getTicketListHandler))))
			sub.Post("/reply", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(replyTicketHandler)))))
			sub.Post("/delete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(deleteTicketHandler))))
		})

		// ============================================================
		// 订单日志 SSE 流路由
		// ============================================================
		api.Route("/orders", func(sub chi.Router) {
			sub.Get("/logs/stream", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(orderLogsStreamHandler))))
		})

		// ============================================================
		// 订单相关路由
		// ============================================================
		api.Route("/order", func(sub chi.Router) {
			sub.Get("/categories", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getOrderCategoriesHandler))))
			sub.Get("/products", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getOrderProductsHandler))))
			sub.Get("/product/detail", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getOrderProductDetailHandler))))
			sub.Get("/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getOrderListHandler))))
			sub.Get("/list/simpleList", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getClassSimpleListHandler))))
			sub.Post("/list/process", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(processOrderHandler)))))
			sub.Post("/list/updateProgress", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updateProgressHandler))))
			sub.Post("/list/batchProcess", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(batchProcessOrderHandler)))))
			sub.Post("/list/updateStatus", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateOrderStatusHandler)))))
			sub.Post("/list/updateDockStatus", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateDockStatusHandler)))))
			sub.Post("/list/resetCycle", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(resetCycleHandler))))
			sub.Post("/list/resetScore", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(resetScoreHandler))))
			sub.Post("/list/resetDuration", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(resetDurationHandler))))
			sub.Post("/list/convertSecondBrush", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(convertSecondBrushHandler))))
			sub.Post("/list/batchDelete", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchDeleteOrderHandler))))
			sub.Post("/list/refresh", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(refreshOrderHandler))))
			sub.Post("/list/batch_refresh", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchRefreshOrderHandler))))
			sub.Post("/list/batch_sync", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchSyncOrderHandler))))
			sub.Post("/list/batchImportRefresh", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(batchImportRefreshHandler))))
			sub.Post("/list/batchRefund", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(batchRefundOrderHandler)))))
			sub.Post("/list/feedback", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(feedbackHandler))))
			sub.Post("/list/pause", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(pauseOrderHandler))))
			sub.Post("/list/updatePassword", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(updatePasswordHandler))))
			sub.Post("/list/queryLog", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(queryLogHandler))))
			sub.Get("/list/logStream", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(queryLogStreamHandler))))
			sub.Get("/list/orderEditInfo", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getOrderEditInfoHandler))))
			sub.Post("/list/editOrder", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(editLongLongOrderHandler))))
			sub.Post("/list/updateYidAndSuccess", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(updateYidAndSuccessHandler)))))
			sub.Post("/query", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(postOrderQueryHandler))))
			sub.Get("/clear_cache", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(clearQueryCourseCacheHandler))))
			sub.Post("/match_create", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(postMatchOrderHandler))))
			sub.Get("/match_jobs", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getMatchJobListHandler))))
			sub.Get("/match_jobs/{jobId}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getMatchJobHandler))))
			sub.Post("/match_jobs/{jobId}/retry", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(retryMatchJobHandler))))
			sub.Post("/create", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(postOrderCreateHandler))))
			sub.Post("/create_no_course", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(postOrderCreateNoCourseHandler))))
			sub.Get("/favorites/cids", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(getFavoriteCIDsHandler))))
			sub.Post("/favorites", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(addFavoriteHandler))))
			sub.Delete("/favorites/{cid}", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(removeFavoriteHandler))))
		})
		// ============================================================
		// 第三方 API 对接路由（apiKeyAuthMiddleware 鉴权：POST uid + key）
		// ============================================================
		api.Route("/v1", func(sub chi.Router) {
			// 泰山套娃标准入口：/api/v1/sxdk/api.php?act=...
			sub.Route("/sxdk", registerCopDockEndpoints)
			sub.Route("/ydsj", registerKillerDockEndpoints)
			sub.Route("/ldrun", registerThunderDockEndpoints)
			sub.Route("/xt", registerXingtuDockEndpoints)
			sub.Route("/juzi_sport", registerJuziDockEndpoints)
			sub.Route("/pojie", registerPojieDockEndpoints)
			registerWhaleDockEndpoints(sub)
			sub.Post("/getBalance", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiGetBalanceHandler))))
			sub.Post("/queryCourse", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiQueryCourseHandler))))
			sub.Post("/createOrder", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiCreateOrderHandler))))
			sub.Post("/queryOrder", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiQueryOrderHandler))))
			sub.Post("/queryOrderBatch", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiQueryOrderBatchHandler))))
			sub.Post("/refreshOrder", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiRefreshOrderHandler))))
			sub.Post("/getClassList", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiGetClassListHandler))))
			sub.Post("/getRemarks", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiGetRemarksHandler))))
			sub.Post("/getFenleiList", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiGetFenleiListHandler))))
			sub.Post("/pauseOrder", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiPauseOrderHandler))))
			sub.Post("/updatePassword", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiUpdatePasswordHandler))))
			sub.Post("/editOrder", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiEditOrderHandler))))
			sub.Get("/queryLogStream", wrap(http.HandlerFunc(apiQueryLogStreamHandler)))
			sub.Get("/queryLocalLogStream", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiQueryLocalLogStreamHandler))))
			sub.Post("/queryLog", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiQueryLogHandler))))
			sub.Post("/feedback", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiFeedbackHandler))))
			sub.Post("/getFeedback", wrap(apiKeyAuthMiddleware(http.HandlerFunc(apiGetFeedbackHandler))))
		})

		api.Route("/system/physical-mall", func(sub chi.Router) {
			sub.Get("/product/list", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalProductListHandler)))))
			sub.Post("/product/add", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalProductAddHandler)))))
			sub.Post("/product/update", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalProductUpdateHandler)))))
			sub.Post("/product/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalProductDeleteHandler)))))
			sub.Post("/product/upload", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalProductUploadHandler)))))
			sub.Get("/order/list", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalOrderListHandler)))))
			sub.Post("/order/adjust-price", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalAdjustPriceHandler)))))
			sub.Post("/order/ship", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalShipOrderHandler)))))
			sub.Post("/order/update-status", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalUpdateOrderStatusHandler)))))
			sub.Post("/order/delete", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalDeleteOrderHandler)))))
			sub.Post("/order/after-sale/audit", wrap(a.AuthService.AuthMiddleware()(adminAuthMiddleware(http.HandlerFunc(adminPhysicalAuditAfterSaleHandler)))))
		})

		// ============================================================

		api.Route("/extras/physical-mall", func(sub chi.Router) {
			sub.Get("/product/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalProductListHandler))))
			sub.Get("/order/list", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalOrderListHandler))))
			sub.Post("/order/create", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalCreateOrderHandler))))
			sub.Post("/order/preorder", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalPreOrderHandler))))
			sub.Post("/order/pay", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalPayOrderHandler))))
			sub.Post("/order/after-sale", wrap(a.AuthService.AuthMiddleware()(http.HandlerFunc(userPhysicalAfterSaleHandler))))
		})

		// ============================================================

	}) // end api route group
}

func main() {
	initRuntimeLogging()
	defer syncRuntimeLogging()
	// 加载.env文件（不中断程序，允许 Docker/云原生环境无 .env 文件运行）
	if err := godotenv.Load(); err != nil {
		log.Printf("警告: 无法加载 .env 文件，将使用系统环境变量: %v", err)
	}

	// 初始化货源 AES 加密密钥（必须在所有加密操作前完成）
	if err := InitHuoyuanAesKey(os.Getenv("HUOYUAN_AES_KEY")); err != nil {
		log.Fatalf("初始化货源加密密钥失败: %v", err)
	}

	// 初始化数据库连接
	if err := initDatabase(); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()
	if err := ensureMatchJobSchema(context.Background()); err != nil {
		log.Fatalf("初始化匹配下单任务表失败: %v", err)
	}
	if err := ensureXingtuSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize xingtu schema: %v", err)
	}
	if err := ensureXingtuEntries(context.Background()); err != nil {
		log.Fatalf("Failed to initialize xingtu menu and scheduler: %v", err)
	}
	if err := ensurePojieSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize pojie schema: %v", err)
	}
	if err := ensurePojieTicketSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize pojie ticket schema: %v", err)
	}
	if err := ensurePojieEntries(context.Background()); err != nil {
		log.Fatalf("Failed to initialize pojie menu and scheduler: %v", err)
	}
	if err := ensureJuziSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize juzi schema: %v", err)
	}
	if err := ensureJuziEntries(context.Background()); err != nil {
		log.Fatalf("Failed to initialize juzi menu and scheduler: %v", err)
	}
	if err := ensurePledgePurchaseSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize pledge purchase schema: %v", err)
	}
	if err := ensureCategoryConfigSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize category config schema: %v", err)
	}
	if err := ensureKillerSportsSchema(context.Background()); err != nil {
		log.Fatalf("Failed to initialize killer sports schema: %v", err)
	}
	if err := ensureKillerSyncTaskConfigs(context.Background()); err != nil {
		log.Fatalf("Failed to initialize killer sync task configs: %v", err)
	}

	// 初始化缓存
	if err := initCache(); err != nil {
		log.Fatalf("Failed to initialize cache: %v", err)
	}
	if xtMenuCreated || pjMenuCreated || jzMenuCreated {
		invalidateMenuCache()
	}

	if err := initPluginModule(context.Background()); err != nil {
		log.Fatalf("Failed to initialize plugin module: %v", err)
	}
	if err := initPhysicalMallModule(context.Background()); err != nil {
		log.Fatalf("Failed to initialize physical mall module: %v", err)
	}

	// 启动定时同步调度器
	StartSyncScheduler()

	// 启动订单下单调度器（生产者-消费者模式，10 Worker 并发处理）
	StartOrderSubmitScheduler()
	StartMatchJobScheduler()

	// 启动批量补刷 Worker 池
	StartRefreshWorkerPool()

	// 启动批量同步调度器（前端触发，订单进度同步）
	StartBatchSyncScheduler()

	// 启动工单同步调度器（查询 status=0 工单，通过模板调用上游 API 同步回复）
	StartWorkorderSyncScheduler()

	// 启动自动退款调度器（检查 status='已退款' 且 dockstatus='1' 的订单，逐个退款）
	StartAutoRefundScheduler()

	// 启动清除未消费代理调度器（清理无余额、无消费记录的僵尸用户）
	StartClearZeroAgentScheduler()

	// 启动订单进度同步调度器（Worker Pool + 批量 DB Writer）
	StartOrderSyncScheduler()

	// 启动批量拉单同步调度器（从上游批量查单接口分页拉取进度回写本地）
	StartPullOrderSyncScheduler()

	// 启动密价价格同步调度器（检查 class 表价格变化，更新密价订单价格，自动添加新上架商品）
	StartPledgePriceSyncScheduler()

	// 启动密价到期检查调度器（到期前复核资格，自动延期或终止）
	StartPledgeExpireScheduler()

	// 启动闪电订单同步调度器（单线程 + SELECT IN 批量查库 + 内存比对 + 200ms 护速）
	StartLightningSyncScheduler()

	// 启动雷电订单同步调度器（单线程 + SELECT IN 批量查库 + 内存比对 + 200ms 护速）
	StartThunderSyncScheduler()

	// 启动鲸鱼订单同步调度器（并发批处理 + SELECT IN 批量查库 + 内存比对 + 热更新引擎）
	StartWhaleSyncScheduler()

	// 启动 ShowDoc 推送 Worker Pool（5 Worker 并发异步推送通知）
	StartPushWorker()

	// 启动 Cloudflare IP 列表同步 Worker（用户IP白名单变更异步同步到 CF 列表，单协程串行防并发修改）
	StartCfIPSyncWorker()

	// 启动杀手运动订单同步调度器（查询 yid 为空的订单，向上游查询并回填）
	StartKillerYdsjSyncScheduler()
	startXingtuScheduler()
	startPojieSyncScheduler()
	startJuziSyncScheduler()

	// 启动杀手运动状态同步调度器（查询已提交订单的最新状态并执行财务结算）
	StartKillerStatusSyncScheduler()

	// 启动杀手运动退款核对调度器（核对退款中订单，上游确认后退款到用户余额）
	StartKillerRefundSyncScheduler()

	// 启动实习打卡订单同步调度器（定时拉取泰山源台 yunOrder，回写本地订单状态）
	StartCopSyncScheduler()

	// 异步执行缓存预热，避免阻塞服务启动
	go WarmAllCaches()

	// 初始化异步日志队列与后台 worker
	logQueue = make(chan LogEntry, 5000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go startLogWorker(ctx, 50, 2*time.Second)
	go StartZhiwenRetention(ctx)
	go StartYouyouSync(ctx)
	// 启动订单操作日志异步落库 Worker（削峰填谷）
	go startOrderLogWorker(ctx, 50, 2*time.Second)
	// 启动商品动态异步落库 Worker（供用户端项目动态页）
	go startProductDynamicWorker(ctx, 50, 2*time.Second)
	// 聊天表结构自检（关键索引缺失直接失败，避免带病运行导致重复消息/会话行爆炸）
	if err := ensureChatSchema(); err != nil {
		log.Fatalf("聊天表结构自检失败: %v", err)
	}
	// 初始化聊天附件元信息表，供文件名查询与磁盘回收使用。
	if err := ensureChatAttachmentSchema(); err != nil {
		log.Fatalf("聊天附件表自检失败: %v", err)
	}
	// 启动聊天会话行异步更新 Worker（消息本体已同步落库，此处只批量合并会话预览/未读）
	StartChatMessageWorker(ctx, 5, 500*time.Millisecond)
	// 启动聊天媒体过期清理（uploads/chat 与 uploads/chatfile 磁盘回收）
	StartChatImageCleanup(ctx)
	StartChatFileCleanup(ctx)
	// 打印附件内容检查配置，避免"以为开了病毒扫描其实没开"
	logChatScanConfig()

	// 初始化认证服务（JWT + RTR 双 Token 架构）
	authSvc, err := NewAuthService()
	if err != nil {
		log.Fatalf("认证服务初始化失败: %v", err)
	}
	log.Println("认证服务初始化成功（JWT + RTR Refresh Token，使用 Redis）")

	// 初始化 Passkey/WebAuthn（未配置生产 RP 域名时保持关闭；测试/开发环境使用 localhost）
	if err := initPasskeyService(); err != nil {
		log.Fatalf("Passkey 服务初始化失败: %v", err)
	}
	if passkeyWebAuthn != nil {
		if err := ensurePasskeySchema(); err != nil {
			log.Fatalf("Passkey 数据表初始化失败: %v", err)
		}
	}

	// 创建 App 实例，将所有依赖注入结构体
	app := &App{
		Router:      chi.NewRouter(),
		AuthService: authSvc,
	}

	// 中间件顺序：Panic 恢复 → 安全响应头 → CORS → 智能压缩
	app.Router.Use(panicRecoveryMiddleware)
	app.Router.Use(requestErrorLoggingMiddleware)
	app.Router.Use(securityHeadersMiddleware)
	app.Router.Use(smartCompressionMiddleware)

	// 非 /api 路由
	app.Router.Handle("/ws", http.HandlerFunc(wsHandler))
	app.Router.Handle("/uploads/*", uploadsFileServer())

	// 注册全部 API 路由
	app.setupRoutes()

	// 启动 HTTP 服务
	port := getEnv("APP_PORT", "")
	if port == "" {
		log.Fatal("错误: 必须设置环境变量 APP_PORT")
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           app.Router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		log.Printf("Gi Admin Pro Server is starting on port %s...", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %s\n", err)
		}
	}()

	// 优雅停机
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("Shutting down server gracefully...")

	// 停止订单下单调度器
	StopOrderSubmitScheduler()
	StopMatchJobScheduler()

	// 停止批量补刷 Worker 池
	StopRefreshWorkerPool()

	// 停止批量同步调度器
	StopBatchSyncScheduler()

	// 停止工单同步调度器
	StopWorkorderSyncScheduler()

	// 停止自动退款调度器
	StopAutoRefundScheduler()

	// 停止清除未消费代理调度器
	StopClearZeroAgentScheduler()

	// 停止批量拉单同步调度器
	StopPullOrderSyncScheduler()

	// 停止订单进度同步调度器
	StopOrderSyncScheduler()

	// 停止密价价格同步调度器
	StopPledgePriceSyncScheduler()

	// 停止密价到期检查调度器
	StopPledgeExpireScheduler()

	// 停止闪电订单同步调度器
	StopLightningSyncScheduler()

	// 停止雷电订单同步调度器
	StopThunderSyncScheduler()

	// 停止鲸鱼订单同步调度器
	StopWhaleSyncScheduler()

	// 停止 ShowDoc 推送 Worker
	StopPushWorker()

	// 停止杀手运动订单同步调度器
	StopKillerYdsjSyncScheduler()
	stopXingtuScheduler()
	stopPojieSyncScheduler()
	stopJuziSyncScheduler()

	// 停止杀手运动状态同步调度器
	StopKillerStatusSyncScheduler()

	// 停止杀手运动退款核对调度器
	StopKillerRefundSyncScheduler()

	// 停止实习打卡订单同步调度器
	StopCopSyncScheduler()

	ctxShutdown, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()

	if err := srv.Shutdown(ctxShutdown); err != nil {
		log.Fatalf("Server forced to shutdown: %v", err)
	}

	log.Println("Server exiting successfully.")
}

// ================================
// 高性能智能压缩中间件 (替代原有的 gzipMiddleware)
// ================================

// 1. 修正类型声明，匹配 gzhttp.NewWrapper 的返回值
var gzWrapper func(http.Handler) http.HandlerFunc

func init() {
	// 初始化高性能压缩包装器
	wrapper, err := gzhttp.NewWrapper(
		gzhttp.MinSize(1024), // 小于 1KB 的数据不压缩，避免网络头开销反而变大
	)
	if err != nil {
		panic("初始化 Gzip 压缩器失败: " + err.Error())
	}
	gzWrapper = wrapper
}

// skipGzipExactPaths 精确匹配的路径（O(1) map 查找）
var skipGzipExactPaths = map[string]struct{}{
	"/ws": {},
}

// skipGzipPrefixes 不需要压缩的路径前缀（O(1) HasPrefix 匹配，比 Contains 快数个数量级）。
// 分类存放：流式接口前缀 / 文件接口前缀 / 回调接口前缀。
var (
	skipGzipStreamPrefixes = []string{
		"/api/order/list/logStream",
		"/api/paper/dedup/",
		"/api/paper/para-edit",
	}
	skipGzipFilePrefixes = []string{
		"/uploads/",
		"/api/upload",
		"/api/paper/orders/download",
		"/api/youyou/paper/download",
		"/api/youyou/dedup/download",
		"/api/youyou/polish/download",
		"/api/youyou/taskbook/download",
		"/api/youyou/proposal/download",
		"/api/youyou/internship/log/download",
		"/api/youyou/internship/weekly/download",
		"/api/youyou/internship/report/download",
		"/api/youyou/format/download",
		"/api/youyou/literature/download",
		"/api/youyou/ppt/download",
		"/api/youyou/gradproject/download/",
		"/api/youyou/gradproject/paper/",
		"/api/youyou/gradproject/case/page",
	}
	skipGzipCallbackPrefixes = []string{
		"/api/recharge/notify",
		"/api/system/recharge-log/callback",
	}
)

func smartCompressionMiddleware(next http.Handler) http.Handler {
	// 将 next 传入 wrapper，生成一个支持压缩的 handler
	gzHandler := gzWrapper(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. WebSocket 精确匹配（Header 判断 + 路径精确查表，O(1)）
		upgrade := r.Header.Get("Upgrade")
		if (r.URL.Path == "/ws" && upgrade == "") ||
			strings.EqualFold(upgrade, "websocket") {
			next.ServeHTTP(w, r)
			return
		}

		// 2. SSE 流式接口：Gzip Buffer 机制破坏实时性
		if r.Header.Get("Accept") == "text/event-stream" {
			next.ServeHTTP(w, r)
			return
		}

		path := r.URL.Path

		// 3. 精确路径 O(1) 查找
		if _, ok := skipGzipExactPaths[path]; ok {
			next.ServeHTTP(w, r)
			return
		}

		// 4. 流式接口前缀匹配（HasPrefix，O(k)，k 为前缀长度）
		for _, prefix := range skipGzipStreamPrefixes {
			if strings.HasPrefix(path, prefix) {
				next.ServeHTTP(w, r)
				return
			}
		}

		// 5. 文件/二进制接口前缀匹配
		for _, prefix := range skipGzipFilePrefixes {
			if strings.HasPrefix(path, prefix) {
				next.ServeHTTP(w, r)
				return
			}
		}

		// 6. 文件接口中可能包含子路径的关键词（screenshot 等），单独处理
		// 仅在精确前缀未命中后降级使用 HasPrefix/HasSuffix
		if strings.HasPrefix(path, "/screenshot") || strings.HasSuffix(path, "screenshot") {
			next.ServeHTTP(w, r)
			return
		}

		// 7. 回调接口前缀匹配
		for _, prefix := range skipGzipCallbackPrefixes {
			if strings.HasPrefix(path, prefix) {
				next.ServeHTTP(w, r)
				return
			}
		}

		// 8. 回调/通知关键词（降级 HasSuffix，仅针对漏网路径）
		if strings.HasSuffix(path, "/callback") || strings.HasSuffix(path, "/notify") {
			next.ServeHTTP(w, r)
			return
		}

		// 其他普通 JSON 接口进入高性能压缩流程
		gzHandler.ServeHTTP(w, r)
	})
}

func uploadsFileServer() http.Handler {
	fileServer := http.StripPrefix("/uploads/", http.FileServer(http.Dir("./uploads")))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		// Windows 会忽略路径段末尾的点或空格，拒绝此类别名以保持目录规则一致。
		for _, segment := range strings.Split(cleanPath, "/") {
			if strings.TrimRight(segment, ". ") != segment {
				http.NotFound(w, r)
				return
			}
		}
		// 缩略图缓存目录不允许直接访问（Windows 文件系统大小写不敏感，统一小写比较）
		lowerPath := strings.ToLower(cleanPath)
		if lowerPath == "/uploads/plugins" || strings.HasPrefix(lowerPath, "/uploads/plugins/") {
			// 插件仅开放具体文件链接，目录列表不能泄露未获准用户的随机文件名。
			storedName := cleanPath[len("/uploads/plugins"):]
			storedName = strings.TrimPrefix(storedName, "/")
			if !isSafeStoredPluginFileName(storedName) {
				http.NotFound(w, r)
				return
			}
			info, err := os.Lstat(filepath.Join(pluginUploadDir, storedName))
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
		}
		if lowerPath == "/uploads/.thumbs" || strings.HasPrefix(lowerPath, "/uploads/.thumbs/") {
			http.NotFound(w, r)
			return
		}
		if lowerPath == "/uploads/chatfile" || strings.HasPrefix(lowerPath, "/uploads/chatfile/") {
			storedName := strings.TrimPrefix(cleanPath, "/uploads/chatfile/")
			serveChatFile(w, r, storedName)
			return
		}

		w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
		// ?thumb=64|128|256|512 按需返回缩略图，生成失败时回退原图
		if sizeStr := r.URL.Query().Get("thumb"); sizeStr != "" {
			if thumbPath, ok := ResolveThumbnail(cleanPath, sizeStr); ok {
				http.ServeFile(w, r, thumbPath)
				return
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

// panicRecoveryMiddleware 捕获所有未处理的 panic，防止进程崩溃
// 恢复后返回 500 JSON 错误响应，并打印堆栈信息
func panicRecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("[PANIC RECOVERED] method=%s path=%s remote=%s error=%v stack=%s", r.Method, safeRequestURL(r), getClientIP(r), err, debug.Stack())
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, writeErr := w.Write([]byte(`{"success":false,"message":"服务器内部错误，请稍后重试","code":500}`))
				if writeErr != nil {
					log.Printf("[PANIC] write response error: %v", writeErr)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}
