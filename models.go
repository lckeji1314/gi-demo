package main

import (
	"time"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

// =============================================================================
// 通用请求/响应结构体
// =============================================================================

// PageRequest 通用分页请求参数
type PageRequest struct {
	Page     int `json:"page"       form:"page"       validate:"min=1"`
	PageSize int `json:"pageSize"   form:"pageSize"   validate:"min=1,max=500"`
}

// PageResponse 通用分页响应结构
type PageResponse[T any] struct {
	Total int64 `json:"total"`
	List  []T   `json:"list"`
}

// APIResponse 统一 API 响应结构
type APIResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Message string      `json:"message,omitempty"`
	Code    int         `json:"code,omitempty"`
}

// APIResponseOK 快速成功响应（data 可为任意类型）
func APIResponseOK(data interface{}) APIResponse {
	return APIResponse{Success: true, Data: data}
}

// APIResponseError 快速错误响应
func APIResponseError(message string, code int) APIResponse {
	return APIResponse{Success: false, Message: message, Code: code}
}

// =============================================================================
// 认证相关结构体
// =============================================================================

// LoginRequest 登录请求参数
type LoginRequest struct {
	Username      string `json:"username"   validate:"required,min=2,max=30"`
	Password      string `json:"password"   validate:"required"`
	CaptchaTicket string `json:"captcha_ticket"` // 滑动拼图验证码票据（第一步人机校验）
	LoginTicket   string `json:"login_ticket"`   // 两步登录第二步通行证（仅 2FA 用户）
	TwoFACode     string `json:"code"`           // Google 2FA 码
}

// RegisterRequest 注册请求参数
type RegisterRequest struct {
	Nickname      string `json:"nickname"   validate:"max=50"`
	Username      string `json:"username"   validate:"required,min=2,max=30"`
	Password      string `json:"password"   validate:"required,min=6"`
	InviteCode    string `json:"inviteCode" validate:"max=20"`
	CaptchaTicket string `json:"captchaTicket"` // 滑动拼图验证码票据
}

// LoginResponseData 登录响应 data 结构
type LoginResponseData struct {
	Token     string `json:"token"`
	TokenType string `json:"tokenType"`
	ExpiresIn int64  `json:"expiresIn"`
}

// RefreshTokenResponse 刷新令牌响应
type RefreshTokenResponse struct {
	AccessToken string `json:"accessToken"`
	TokenType   string `json:"tokenType"`
	ExpiresIn   int64  `json:"expiresIn"`
}

// =============================================================================
// 数据库配置结构体（仅用于初始化连接，不参与 ORM）
// =============================================================================

// DatabaseConfig 数据库连接配置
type DatabaseConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Database string
}

// =============================================================================
// 认证缓存结构体
// =============================================================================

// CachedUserInfo 用户信息缓存结构
type CachedUserInfo struct {
	Active      int             `json:"active"`
	Roles       string          `json:"roles"`
	Permissions string          `json:"permissions"`
	Name        string          `json:"name"`
	Avatar      string          `json:"avatar"`
	Addprice    decimal.Decimal `json:"addprice"`
}

// UserActivity 用户活动信息
type UserActivity struct {
	LastOperationTime string    `json:"lastOperationTime"` // RFC3339，精确到秒
	LastOperationIP   string    `json:"lastOperationIP"`
	LastSeen          time.Time `json:"-"` // 不序列化，仅供 TTL 清理使用
}

type PuzzleCaptchaRecord struct {
	TargetX     int                  `json:"targetX"`
	TargetY     int                  `json:"targetY"`
	CaptchaType string               `json:"captchaType,omitempty"`
	ClickDots   []CaptchaClickTarget `json:"clickDots,omitempty"`
	RotateAngle int                  `json:"rotateAngle,omitempty"`
	Attempts    int                  `json:"attempts"`
	RequestHash string               `json:"requestHash"`
	CreatedAt   time.Time            `json:"createdAt"`
	LastAccess  time.Time            `json:"lastAccess"`
}

type CaptchaClickTarget struct {
	Index  int `json:"index"`
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type PuzzleCaptchaTicketRecord struct {
	CaptchaType string    `json:"captchaType,omitempty"`
	Scene       string    `json:"scene"`
	RequestHash string    `json:"requestHash"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ForgotPasswordRecord 忘记密码重置票据（Redis 只存验证码哈希，不存明文）
type ForgotPasswordRecord struct {
	UID         int64     `json:"uid"`
	Username    string    `json:"username"`
	CodeHash    string    `json:"codeHash"`
	RequestHash string    `json:"requestHash"`
	CreatedAt   time.Time `json:"createdAt"`
	Attempts    int       `json:"attempts"`
}

type PendingLogin2FARecord struct {
	UID         int64     `json:"uid"`
	Username    string    `json:"username"`
	RequestHash string    `json:"requestHash"`
	CreatedAt   time.Time `json:"createdAt"`
}

// =============================================================================
// 数据库行结构体（仅供 sqlx 查询映射使用）
// 原则：
//   - 已知 NOT NULL 的字段使用对应值类型，不使用指针
//   - 允许 NULL 的字段使用指针
//   - JSON 标签仅在直接暴露给前端时添加（db 行不暴露前端）
// =============================================================================

// UserRowDB 用户行结构体（仅做数据库映射）
// 用于 getUserRowByUID / getUserByUsername
type UserRowDB struct {
	Uid             int64  `db:"uid"`
	User            string `db:"user"`
	Pass            string `db:"pass"`
	DockKey         string `db:"dock_key"` // SHA-256 哈希后存储，非 NULL 默认 "0"
	Google2FaSecret string `db:"google2fa_secret"`
	DockUid         string `db:"dock_uid"`
}

// ToUserRow 将 UserRowDB 转换为安全的 API 行（隐藏敏感字段）
func (r *UserRowDB) ToUserRow() UserRow {
	return UserRow{
		Uid:             r.Uid,
		User:            r.User,
		DockKey:         r.DockKey,
		DockUid:         r.DockUid,
		Google2FaSecret: r.Google2FaSecret,
	}
}

// UserRow 安全版用户行结构体（不含密码，用于内部传递）
type UserRow struct {
	Uid             int64  `json:"uid"`
	User            string `json:"user"`
	DockKey         string `json:"dockKey"`
	DockUid         string `json:"dockUid"`
	Google2FaSecret string `json:"google2FaSecret"`
}

// UserMoneyRow 用户余额和等级结构体
type UserMoneyRow struct {
	Money    decimal.Decimal `db:"money"`
	Addprice decimal.Decimal `db:"addprice"`
}

// UserMoneyOnlyRow 仅用户余额结构体
type UserMoneyOnlyRow struct {
	Money float64 `db:"money"` // 余额已在 DB 层做类型转换，此处用 float64
}

// UserProfileDB 用户资料行结构体（直接映射数据库）
// 注意：数据库中所有字段均允许 NULL，所以用指针
type UserProfileDB struct {
	Name            *string `db:"name"`
	Avatar          *string `db:"avatar"`
	Roles           *string `db:"roles"`
	Permissions     *string `db:"permissions"`
	Active          *int64  `db:"active"`
	User            *string `db:"user"`
	Money           *string `db:"money"`
	Money2          *string `db:"money2"`
	Addprice        *string `db:"addprice"`
	IpAddress       *string `db:"ip_address"`
	Google2FaSecret *string `db:"google2fa_secret"`
	Yqm             *string `db:"yqm"`
	Yqprice         *string `db:"yqprice"`
	Notice          *string `db:"notice"`
	Tuisongtoken    *string `db:"tuisongtoken"`
	DockKey         *string `db:"dock_key"`
	DockUid         *string `db:"dock_uid"`
	Tongzhi         *string `db:"tongzhi"`
	Fayz            *string `db:"2fayz"`
	ZxczJSON        *string `db:"zxcz_json"`
}

// ToUserProfile API converts UserProfileDB → UserProfile（统一暴露给前端）
func (r *UserProfileDB) ToUserProfile() UserProfile {
	dp := func(s *string) decimal.Decimal {
		if s == nil {
			return decimal.Zero
		}
		d, _ := decimal.NewFromString(*s)
		return d
	}
	money, _ := decimal.NewFromString(SafeStr(r.Money))
	money2, _ := decimal.NewFromString(SafeStr(r.Money2))
	return UserProfile{
		Name:            SafeStr(r.Name),
		Avatar:          SafeStr(r.Avatar),
		Roles:           SafeStr(r.Roles),
		Permissions:     SafeStr(r.Permissions),
		Active:          SafeInt64(r.Active),
		User:            SafeStr(r.User),
		Money:           money,
		Money2:          money2,
		Addprice:        dp(r.Addprice),
		IpAddress:       SafeStr(r.IpAddress),
		Google2FaSecret: SafeStr(r.Google2FaSecret),
		Yqm:             SafeStr(r.Yqm),
		Yqprice:         SafeStr(r.Yqprice),
		Notice:          SafeStr(r.Notice),
		Tuisongtoken:    SafeStr(r.Tuisongtoken),
		DockKey:         SafeStr(r.DockKey),
		DockUid:         SafeStr(r.DockUid),
		Tongzhi:         SafeStr(r.Tongzhi),
		Fayz:            SafeStr(r.Fayz),
		ZxczJSON:        SafeStr(r.ZxczJSON),
	}
}

// UserProfile 用户资料 API 结构体（统一暴露给前端）
// 所有金额字段使用 decimal.Decimal，所有字段为值类型（非指针）
type UserProfile struct {
	Name            string          `json:"name"`
	Avatar          string          `json:"avatar"`
	Roles           string          `json:"roles"`
	Permissions     string          `json:"permissions"`
	Active          int64           `json:"active"`
	User            string          `json:"user"`
	Money           decimal.Decimal `json:"money"`
	Money2          decimal.Decimal `json:"money2"`
	Addprice        decimal.Decimal `json:"addprice"`
	IpAddress       string          `json:"ipAddress"`
	Google2FaSecret string          `json:"google2FaSecret"`
	Yqm             string          `json:"yqm"`
	Yqprice         string          `json:"yqprice"`
	Notice          string          `json:"notice"`
	Tuisongtoken    string          `json:"tuisongtoken"`
	DockKey         string          `json:"dockKey"`
	DockUid         string          `json:"dockUid"`
	Tongzhi         string          `json:"tongzhi"`
	Fayz            string          `json:"fayz"`
	ZxczJSON        string          `json:"zxczJson"`
}

// OrderRow 订单行结构体（数据库映射）
type OrderRow struct {
	OID           string           `db:"oid"`
	UID           int64            `db:"uid"`
	CID           int64            `db:"cid"`
	Ptname        string           `db:"ptname"`
	School        string           `db:"school"`
	User          string           `db:"user"`
	Pass          string           `db:"pass"`
	KCID          string           `db:"kcid"`
	KCname        string           `db:"kcname"`
	Noun          string           `db:"noun"`
	Cost          *decimal.Decimal `db:"cost"`
	Addtime       string           `db:"addtime"`
	Dockstatus    string           `db:"dockstatus"`
	Status        string           `db:"status"`
	Remarks       string           `db:"remarks"`
	Process       string           `db:"process"`
	ExamStartTime string           `db:"examStartTime"`
	ExamEndTime   string           `db:"examEndTime"`
	Yid           string           `db:"yid"`
	Hid           string           `db:"hid"`
	Bsnum         string           `db:"bsnum"`
	Ddremark      string           `db:"ddremark"`
}

// HuoyuanRow 货源行结构体（数据库映射）
type HuoyuanRow struct {
	ID     int64  `db:"id"`
	Hid    string `db:"hid"`
	Pt     string `db:"pt"`
	Name   string `db:"name"`
	URL    string `db:"url"`
	User   string `db:"user"`
	Pass   string `db:"pass"`
	Status int    `db:"status"`
}

// ConfigRowDB 配置行结构体（数据库映射）
type ConfigRowDB struct {
	ConfigKey   string `db:"config_key"`
	ConfigValue string `db:"config_value"`
}

// ConfigRow 配置项结构体（API 暴露）
type ConfigRow struct {
	ConfigKey   string `json:"configKey"   db:"config_key"`
	ConfigValue string `json:"configValue" db:"config_value"`
	Configured  bool   `json:"configured,omitempty" db:"-"`
}

// MenuRow 菜单行结构体（数据库映射）
type MenuRow struct {
	ID         *string `db:"id"`
	ParentID   *string `db:"parentId"`
	Path       *string `db:"path"`
	Component  *string `db:"component"`
	Redirect   *string `db:"redirect"`
	Type       *int    `db:"type"`
	Title      *string `db:"title"`
	SvgIcon    *string `db:"svgIcon"`
	Icon       *string `db:"icon"`
	KeepAlive  *bool   `db:"keepAlive"`
	Hidden     *bool   `db:"hidden"`
	Sort       *int    `db:"sort"`
	ActiveMenu *string `db:"activeMenu"`
	Breadcrumb *bool   `db:"breadcrumb"`
	Status     *int    `db:"status"`
	Permission *string `db:"permission"`
	ShowInTabs *bool   `db:"showInTabs"`
	Affix      *bool   `db:"affix"`
	AlwaysShow *bool   `db:"alwaysShow"`
}

// NoticeRow 公告行结构体
type NoticeRow struct {
	ID      *int64  `db:"id"`
	Title   *string `db:"title"`
	Content *string `db:"content"`
	Status  *int    `db:"status"`
	Type    *int    `db:"type"`
}

// GradeRow 等级行结构体（数据库映射，指针字段兼容 NULL）
type GradeRow struct {
	ID       *int64           `db:"id"`
	Name     *string          `db:"name"`
	Status   *int             `db:"status"`
	Sort     *int             `db:"sort"`
	Addprice *decimal.Decimal `db:"addprice"`
	Money    *decimal.Decimal `db:"money"`
	Addkf    *int64           `db:"addkf"`
	Xgkf     *int64           `db:"xgkf"`
}

// CategoryRow 分类行结构体
type CategoryRow struct {
	ID       *int64  `db:"id"`
	Name     *string `db:"name"`
	ParentID *int64  `db:"parentId"`
	Sort     *int    `db:"sort"`
	Status   *int    `db:"status"`
}

// ClassRowDB 班级行结构体（数据库映射，指针字段兼容 NULL）
type ClassRowDB struct {
	ID      *int64   `db:"cid"`
	Sort    *float64 `db:"sort"`
	Name    *string  `db:"name"`
	Price   *string  `db:"price"`
	Yunsuan *string  `db:"yunsuan"`
	Content *string  `db:"content"`
	Fenlei  *string  `db:"fenlei"`
	Remarks *string  `db:"remarks"`
	Status  *int     `db:"status"`
}

// ClassRow 班级结构体（非指针，用于 API/缓存传递）
type ClassRow struct {
	ID      int64   `db:"cid"`
	Sort    float64 `db:"sort"`
	Name    string  `db:"name"`
	Price   string  `db:"price"`
	Yunsuan string  `db:"yunsuan"`
	Content string  `db:"content"`
	Fenlei  string  `db:"fenlei"`
	Remarks string  `db:"remarks"`
	Status  int     `db:"status"`
}

// ClassRowAPI 班级 API 响应结构体（金额字段使用 decimal.Decimal）
type ClassRowAPI struct {
	ID      int64           `json:"id"`
	Sort    float64         `json:"sort"`
	Name    string          `json:"name"`
	Price   decimal.Decimal `json:"price"`
	Yunsuan string          `json:"yunsuan"`
	Content string          `json:"content"`
	Fenlei  string          `json:"fenlei"`
	Remarks string          `json:"remarks"`
	Status  int             `json:"status"`
}

// ToClassRow converts ClassRowDB → ClassRow
func (r *ClassRowDB) ToClassRow() ClassRow {
	return ClassRow{
		ID:      SafeInt64(r.ID),
		Sort:    SafeFloat(r.Sort),
		Name:    SafeStr(r.Name),
		Price:   SafeStr(r.Price),
		Yunsuan: SafeStr(r.Yunsuan),
		Content: SafeStr(r.Content),
		Fenlei:  SafeStr(r.Fenlei),
		Remarks: SafeStr(r.Remarks),
		Status:  SafeInt(r.Status),
	}
}

// ToClassRowAPI converts ClassRow → ClassRowAPI
func (r *ClassRow) ToClassRowAPI() ClassRowAPI {
	dp := func(s string) decimal.Decimal {
		d, _ := decimal.NewFromString(s)
		return d
	}
	return ClassRowAPI{
		ID:      r.ID,
		Sort:    r.Sort,
		Name:    r.Name,
		Price:   dp(r.Price),
		Yunsuan: r.Yunsuan,
		Content: r.Content,
		Fenlei:  r.Fenlei,
		Remarks: r.Remarks,
		Status:  r.Status,
	}
}

// ToClassRowDB converts ClassRow → ClassRowDB
func (r *ClassRow) ToClassRowDB() ClassRowDB {
	return ClassRowDB{
		ID:      &r.ID,
		Sort:    &r.Sort,
		Name:    &r.Name,
		Price:   &r.Price,
		Yunsuan: &r.Yunsuan,
		Content: &r.Content,
		Fenlei:  &r.Fenlei,
		Remarks: &r.Remarks,
		Status:  &r.Status,
	}
}

// CountRow 计数结果行结构体
type CountRow struct {
	Count int `db:"COUNT(*)"`
}

// OrderOIDRow 订单 OID 查询结构体
type OrderOIDRow struct {
	OID *string `db:"oid"`
}

// =============================================================================
// 闪电运动订单结构体
// =============================================================================

// LightningOrder 闪电运动订单结构体
type LightningOrder struct {
	ID          int64           `json:"id"            db:"id"`
	UID         int64           `json:"uid"           db:"uid"`
	Platform    string          `json:"platform"      db:"platform"`
	AggOrderID  string          `json:"aggOrderId"    db:"agg_order_id"`
	SdxyOrderID string          `json:"sdxyOrderId"   db:"sdxy_order_id"`
	User        string          `json:"user"          db:"user"`
	Pass        string          `json:"pass"          db:"pass"`
	School      string          `json:"school"        db:"school"`
	Num         int             `json:"num"           db:"num"`
	Distance    decimal.Decimal `json:"distance"      db:"distance"`
	RunType     string          `json:"runType"       db:"run_type"`
	RunRule     string          `json:"runRule"       db:"run_rule"`
	Pause       int             `json:"pause"         db:"pause"`
	Status      string          `json:"status"         db:"status"`
	Fees        decimal.Decimal `json:"fees"           db:"fees"`
	CreatedAt   string          `json:"createTime"    db:"created_at"`
}

// LightningOrderLog 闪电运动订单日志结构体
type LightningOrderLog struct {
	ID         int64  `json:"id"`
	OrderID    int64  `json:"orderId"`
	Type       string `json:"type"`
	Content    string `json:"content"`
	Status     string `json:"status"`
	CreateTime string `json:"createTime"`
}

// =============================================================================
// 商城模块结构体
// =============================================================================

// MallBasicInfo 商城基本信息（存储于 lc_study_user.touristdata JSON 字段）
type MallBasicInfo struct {
	MallName       string `json:"mall_name"`
	MallNotice     string `json:"mall_notice"`
	ShowFakeOrders int    `json:"show_fake_orders"` // 是否开启随机下单通知展示 0/1
}

// MallPayConfig 易支付配置 + 支付通道开启（存储于 lc_study_user.paydata JSON 字段）
type MallPayConfig struct {
	EpayURL   string `json:"epay_url"`
	EpayPID   string `json:"epay_pid"`
	EpayKey   string `json:"epay_key"`
	PayAlipay int    `json:"pay_alipay"`
	PayWxpay  int    `json:"pay_wxpay"`
	PayQqpay  int    `json:"pay_qqpay"`
}

// MallStoreDomainRow 商城域名占用查询行
type MallStoreDomainRow struct {
	UID         int64  `db:"uid"`
	StoreDomain string `db:"storedomain"`
}

// =============================================================================
// 菜单结构体（API 暴露给前端）
// =============================================================================

// MenuItem 菜单项结构体
type MenuItem struct {
	ID         string      `json:"id"`
	ParentID   string      `json:"parentId"`
	Path       string      `json:"path"`
	Component  string      `json:"component"`
	Redirect   string      `json:"redirect"`
	Type       int         `json:"type"`
	Title      string      `json:"title"`
	SvgIcon    string      `json:"svgIcon"`
	Icon       string      `json:"icon"`
	KeepAlive  bool        `json:"keepAlive"`
	Hidden     bool        `json:"hidden"`
	Sort       int         `json:"sort"`
	ActiveMenu string      `json:"activeMenu"`
	Breadcrumb bool        `json:"breadcrumb"`
	Status     int         `json:"status"`
	Roles      []string    `json:"roles"`
	Permission string      `json:"permission"`
	ShowInTabs bool        `json:"showInTabs"`
	Affix      bool        `json:"affix"`
	AlwaysShow bool        `json:"alwaysShow"`
	Children   []*MenuItem `json:"children"`
}

// =============================================================================
// 用户列表相关结构体（API 暴露）
// =============================================================================

// UserItem 用户列表项
type UserItem struct {
	ID             string          `json:"id"`
	Username       string          `json:"username"`
	Nickname       string          `json:"nickname"`
	Avatar         string          `json:"avatar"`
	Roles          string          `json:"roles"`
	Permissions    string          `json:"permissions"`
	Status         int             `json:"status"`
	CreateTime     string          `json:"createTime"`
	Disabled       bool            `json:"disabled"`
	Level          decimal.Decimal `json:"level"`
	ParentUID      string          `json:"parentUid"`
	Balance        decimal.Decimal `json:"balance"`
	PledgedBalance decimal.Decimal `json:"pledgedBalance"`
	IPAddress      string          `json:"ipAddress"`
	TwoFactorAuth  bool            `json:"twoFactorAuth"`
	CrossAccount   bool            `json:"crossAccount"`
}

// =============================================================================
// 日志结构体
// =============================================================================

// LogEntry 日志条目
type LogEntry struct {
	ID              int64           `json:"id"`
	Title           string          `json:"title"`
	Content         string          `json:"content"`
	OperationTime   time.Time       `json:"operationTime"`
	ConsumeAmount   decimal.Decimal `json:"consumeAmount"`
	RemainingAmount decimal.Decimal `json:"remainingAmount"`
	UID             int64           `json:"uid"`
}

// =============================================================================
// 模板执行上下文与响应映射
// =============================================================================

// ApiTemplate API 模板结构体（数据库映射）
type ApiTemplate struct {
	ID          int64   `db:"id"`
	Pt          *string `db:"hid"`
	Action      *string `db:"action"`
	Method      *string `db:"method"`
	Path        *string `db:"path"`
	Encode      *string `db:"encode"` // form | json | query
	ParamsJSON  *string `db:"params_json"`
	HeadersJSON *string `db:"headers_json"`
	RespMapJSON *string `db:"resp_map_json"`
	SuccessRule *string `db:"success_rule"`
	TimeoutMs   *int    `db:"timeout_ms"`
	Retry       *int    `db:"retry"`
	Remark      *string `db:"remark"`
	Enabled     *bool   `db:"enabled"`
}

// GetParamsJSON 获取参数 JSON（转换为 json.RawMessage）
func (t *ApiTemplate) GetParamsJSON() json.RawMessage {
	if t.ParamsJSON == nil || *t.ParamsJSON == "" {
		return nil
	}
	return json.RawMessage(*t.ParamsJSON)
}

// GetHeadersJSON 获取头 JSON（转换为 json.RawMessage）
func (t *ApiTemplate) GetHeadersJSON() json.RawMessage {
	if t.HeadersJSON == nil || *t.HeadersJSON == "" {
		return nil
	}
	return json.RawMessage(*t.HeadersJSON)
}

// GetRespMapJSON 获取响应映射 JSON（转换为 json.RawMessage）
func (t *ApiTemplate) GetRespMapJSON() json.RawMessage {
	if t.RespMapJSON == nil || *t.RespMapJSON == "" {
		return nil
	}
	return json.RawMessage(*t.RespMapJSON)
}

// ContextBundle 模板执行上下文
type ContextBundle struct {
	Huoyuan   map[string]interface{} `json:"Huoyuan"`
	Order     map[string]interface{} `json:"Order"`
	Orderform map[string]interface{} `json:"Orderform"`
	Input     map[string]interface{} `json:"Input"`
	Ddremark  map[string]interface{} `json:"Ddremark"`
}

// RespMapConfig 响应映射配置
type RespMapConfig struct {
	SuccessPath  string            `json:"success_path"`
	SuccessValue interface{}       `json:"success_value"`
	Map          map[string]string `json:"map"`
	TimeField    string            `json:"time_field"`
	ContentField string            `json:"content_field"`
	LogType      string            `json:"log_type"` // "query" 普通查询 | "stream" SSE 实时推送
	ArrayPath    string            `json:"array_path"`
	Match        map[string]string `json:"match"`
}

// DictOption 字典选项结构体
type DictOption struct {
	Label    interface{} `json:"label"`
	Value    interface{} `json:"value"`
	TagProps *TagProps   `json:"tagProps,omitempty"`
}

// TagProps 标签属性
type TagProps struct {
	Color string `json:"color,omitempty"`
}
