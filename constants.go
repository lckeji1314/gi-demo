package main

// 订单状态常量
const (
	DockStatusPending = "0" // 待处理
	DockStatusSuccess = "1" // 成功
	DockStatusFailed  = "2" // 失败
	DockStatusUnpaid  = "8" // 未支付
)

// 订单号生成常量
const (
	OrderIDRandomMin = 100
	OrderIDRandomMax = 999
)
