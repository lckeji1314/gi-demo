package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
)

const (
	physicalMallOrderStatusPendingPay  = "pending_pay"
	physicalMallOrderStatusPendingShip = "pending_ship"
	physicalMallOrderStatusShipped     = "shipped"
	physicalMallOrderStatusCompleted   = "completed"
	physicalMallOrderStatusRejected    = "rejected"
	physicalMallOrderStatusRefunding   = "refunding"
	physicalMallOrderStatusRefunded    = "refunded"
	physicalMallOrderStatusReturnReq   = "return_requested"
	physicalMallOrderStatusReturning   = "returning"
	physicalMallOrderStatusClosed      = "closed"

	physicalMallProductStatusOff = 0
	physicalMallProductStatusOn  = 1
)

type physicalProductRequest struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name" validate:"required,max=120"`
	Description string   `json:"description" validate:"max=2000"`
	Price       string   `json:"price" validate:"required"`
	Stock       int      `json:"stock"`
	Status      int      `json:"status" validate:"oneof=0 1"`
	Images      []string `json:"images"`
}

type physicalProductRow struct {
	ID          int64   `db:"id"`
	Name        string  `db:"name"`
	Description string  `db:"description"`
	Price       string  `db:"price"`
	Stock       int     `db:"stock"`
	Status      int     `db:"status"`
	ImagesJSON  *string `db:"images_json"`
	Sales       int     `db:"sales"`
	CreatedAt   string  `db:"created_at"`
	UpdatedAt   string  `db:"updated_at"`
}

type physicalProductResp struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Price       string   `json:"price"`
	Stock       int      `json:"stock"`
	Status      int      `json:"status"`
	Images      []string `json:"images"`
	Sales       int      `json:"sales"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

type physicalOrderRow struct {
	ID              int64   `db:"id"`
	OrderNo         string  `db:"order_no"`
	UID             int64   `db:"uid"`
	ProductID       int64   `db:"product_id"`
	ProductName     string  `db:"product_name"`
	ProductImage    string  `db:"product_image"`
	Quantity        int     `db:"quantity"`
	UnitPrice       string  `db:"unit_price"`
	OriginalAmount  string  `db:"original_amount"`
	PayAmount       string  `db:"pay_amount"`
	PaidAmount      string  `db:"paid_amount"`
	PriceEdited     int     `db:"price_edited"`
	Status          string  `db:"status"`
	Consignee       string  `db:"consignee"`
	Address         string  `db:"address"`
	Phone           string  `db:"phone"`
	Remark          string  `db:"remark"`
	ExpressCompany  string  `db:"express_company"`
	TrackingNo      string  `db:"tracking_no"`
	AdminRemark     string  `db:"admin_remark"`
	AfterSaleType   string  `db:"after_sale_type"`
	AfterSaleReason string  `db:"after_sale_reason"`
	AfterSaleStatus string  `db:"after_sale_status"`
	AfterSaleReply  string  `db:"after_sale_reply"`
	RefundAmount    string  `db:"refund_amount"`
	PaidAt          *string `db:"paid_at"`
	ShippedAt       *string `db:"shipped_at"`
	CompletedAt     *string `db:"completed_at"`
	CreatedAt       string  `db:"created_at"`
	UpdatedAt       string  `db:"updated_at"`
}

type physicalOrderResp struct {
	ID              int64  `json:"id"`
	OrderNo         string `json:"order_no"`
	UID             int64  `json:"uid"`
	ProductID       int64  `json:"product_id"`
	ProductName     string `json:"product_name"`
	ProductImage    string `json:"product_image"`
	Quantity        int    `json:"quantity"`
	UnitPrice       string `json:"unit_price"`
	OriginalAmount  string `json:"original_amount"`
	PayAmount       string `json:"pay_amount"`
	PaidAmount      string `json:"paid_amount"`
	PriceEdited     int    `json:"price_edited"`
	Status          string `json:"status"`
	Consignee       string `json:"consignee"`
	Address         string `json:"address"`
	Phone           string `json:"phone"`
	Remark          string `json:"remark"`
	ExpressCompany  string `json:"express_company"`
	TrackingNo      string `json:"tracking_no"`
	AdminRemark     string `json:"admin_remark"`
	AfterSaleType   string `json:"after_sale_type"`
	AfterSaleReason string `json:"after_sale_reason"`
	AfterSaleStatus string `json:"after_sale_status"`
	AfterSaleReply  string `json:"after_sale_reply"`
	RefundAmount    string `json:"refund_amount"`
	PaidAt          string `json:"paid_at"`
	ShippedAt       string `json:"shipped_at"`
	CompletedAt     string `json:"completed_at"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

func initPhysicalMallModule(ctx context.Context) error {
	if err := ensurePhysicalMallTables(ctx); err != nil {
		return err
	}
	return nil
}

func ensurePhysicalMallTables(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS lc_study_physical_product (
			id BIGINT NOT NULL AUTO_INCREMENT,
			name VARCHAR(120) NOT NULL,
			description TEXT NULL,
			price DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			stock INT NOT NULL DEFAULT 0,
			status TINYINT NOT NULL DEFAULT 1,
			images_json JSON NULL,
			sales INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			PRIMARY KEY (id),
			KEY idx_physical_product_status (status),
			KEY idx_physical_product_created_at (created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE IF NOT EXISTS lc_study_physical_order (
			id BIGINT NOT NULL AUTO_INCREMENT,
			order_no VARCHAR(64) NOT NULL,
			uid BIGINT NOT NULL,
			product_id BIGINT NOT NULL,
			product_name VARCHAR(120) NOT NULL,
			product_image VARCHAR(500) NOT NULL DEFAULT '',
			quantity INT NOT NULL DEFAULT 1,
			unit_price DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			original_amount DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			pay_amount DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			paid_amount DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			price_edited TINYINT NOT NULL DEFAULT 0,
			status VARCHAR(32) NOT NULL DEFAULT 'pending_ship',
			consignee VARCHAR(60) NOT NULL,
			address VARCHAR(255) NOT NULL,
			phone VARCHAR(30) NOT NULL,
			remark VARCHAR(500) NOT NULL DEFAULT '',
			express_company VARCHAR(120) NOT NULL DEFAULT '',
			tracking_no VARCHAR(120) NOT NULL DEFAULT '',
			admin_remark VARCHAR(500) NOT NULL DEFAULT '',
			after_sale_type VARCHAR(32) NOT NULL DEFAULT '',
			after_sale_reason VARCHAR(500) NOT NULL DEFAULT '',
			after_sale_status VARCHAR(32) NOT NULL DEFAULT '',
			after_sale_reply VARCHAR(500) NOT NULL DEFAULT '',
			refund_amount DECIMAL(10,2) NOT NULL DEFAULT 0.00,
			paid_at DATETIME NULL,
			shipped_at DATETIME NULL,
			completed_at DATETIME NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			PRIMARY KEY (id),
			UNIQUE KEY uq_physical_order_no (order_no),
			KEY idx_physical_order_uid (uid),
			KEY idx_physical_order_status (status),
			KEY idx_physical_order_product (product_id),
			KEY idx_physical_order_created_at (created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	}
	for _, stmt := range statements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func physicalProductToResp(row physicalProductRow) physicalProductResp {
	return physicalProductResp{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		Price:       formatMoneyString(row.Price),
		Stock:       row.Stock,
		Status:      row.Status,
		Images:      decodeStringJSONList(SafeStr(row.ImagesJSON)),
		Sales:       row.Sales,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
	}
}

func physicalOrderToResp(row physicalOrderRow) physicalOrderResp {
	return physicalOrderResp{
		ID:              row.ID,
		OrderNo:         row.OrderNo,
		UID:             row.UID,
		ProductID:       row.ProductID,
		ProductName:     row.ProductName,
		ProductImage:    row.ProductImage,
		Quantity:        row.Quantity,
		UnitPrice:       formatMoneyString(row.UnitPrice),
		OriginalAmount:  formatMoneyString(row.OriginalAmount),
		PayAmount:       formatMoneyString(row.PayAmount),
		PaidAmount:      formatMoneyString(row.PaidAmount),
		PriceEdited:     row.PriceEdited,
		Status:          row.Status,
		Consignee:       row.Consignee,
		Address:         row.Address,
		Phone:           row.Phone,
		Remark:          row.Remark,
		ExpressCompany:  row.ExpressCompany,
		TrackingNo:      row.TrackingNo,
		AdminRemark:     row.AdminRemark,
		AfterSaleType:   row.AfterSaleType,
		AfterSaleReason: row.AfterSaleReason,
		AfterSaleStatus: row.AfterSaleStatus,
		AfterSaleReply:  row.AfterSaleReply,
		RefundAmount:    formatMoneyString(row.RefundAmount),
		PaidAt:          SafeStr(row.PaidAt),
		ShippedAt:       SafeStr(row.ShippedAt),
		CompletedAt:     SafeStr(row.CompletedAt),
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

func decodeStringJSONList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func encodeStringJSONList(list []string) (string, error) {
	cleaned := make([]string, 0, len(list))
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.HasPrefix(item, "/uploads/") && !strings.HasPrefix(item, "http://") && !strings.HasPrefix(item, "https://") {
			return "", fmt.Errorf("图片地址不合法")
		}
		if len(item) > 500 {
			return "", fmt.Errorf("图片地址过长")
		}
		cleaned = append(cleaned, item)
	}
	if len(cleaned) > 9 {
		return "", fmt.Errorf("最多上传 9 张商品图片")
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func parseMoneyAmount(raw string) (decimal.Decimal, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return decimal.Zero, fmt.Errorf("金额不能为空")
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, fmt.Errorf("金额格式不正确")
	}
	if d.IsNegative() {
		return decimal.Zero, fmt.Errorf("金额不能为负数")
	}
	return d.Round(2), nil
}

func formatMoneyString(raw string) string {
	d, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return "0.00"
	}
	return d.Round(2).StringFixed(2)
}

func listPhysicalProductsSQL(ctx context.Context, where string, args []interface{}, pageSize, offset int) ([]physicalProductRow, int, error) {
	var rows []physicalProductRow
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, pageSize, offset)
	if err := db.SelectContext(ctx, &rows, `SELECT id, name, description, price, stock, status, images_json, sales,
		DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
		DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_physical_product `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...); err != nil {
		return nil, 0, err
	}
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_physical_product "+where, args...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func adminPhysicalProductListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))

	where := "WHERE 1=1"
	args := []interface{}{}
	if keyword != "" {
		where += " AND name LIKE ?"
		args = append(args, "%"+keyword+"%")
	}
	if status != "" {
		v, err := strconv.Atoi(status)
		if err == nil && (v == 0 || v == 1) {
			where += " AND status = ?"
			args = append(args, v)
		}
	}

	rows, total, err := listPhysicalProductsSQL(r.Context(), where, args, pageSize, offset)
	if err != nil {
		sendError(w, "查询商品失败", 500)
		return
	}
	records := make([]physicalProductResp, 0, len(rows))
	for _, row := range rows {
		records = append(records, physicalProductToResp(row))
	}
	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "查询成功")
}

func userPhysicalProductListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))

	where := "WHERE status = 1"
	args := []interface{}{}
	if keyword != "" {
		where += " AND name LIKE ?"
		args = append(args, "%"+keyword+"%")
	}
	rows, total, err := listPhysicalProductsSQL(r.Context(), where, args, pageSize, offset)
	if err != nil {
		sendError(w, "查询商品失败", 500)
		return
	}
	records := make([]physicalProductResp, 0, len(rows))
	for _, row := range rows {
		records = append(records, physicalProductToResp(row))
	}
	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "查询成功")
}

func adminPhysicalProductAddHandler(w http.ResponseWriter, r *http.Request) {
	var req physicalProductRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	price, err := parseMoneyAmount(req.Price)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	if req.Stock < 0 {
		sendError(w, "库存不能为负数", 400)
		return
	}
	imagesJSON, err := encodeStringJSONList(req.Images)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	result, err := db.ExecContext(r.Context(), `INSERT INTO lc_study_physical_product
		(name, description, price, stock, status, images_json)
		VALUES (?, ?, ?, ?, ?, ?)`,
		CleanStr(req.Name), CleanStr(req.Description), price.StringFixed(2), req.Stock, req.Status, imagesJSON)
	if err != nil {
		sendError(w, "新增商品失败", 500)
		return
	}
	id, _ := result.LastInsertId()
	sendSuccess(w, map[string]interface{}{"id": id}, "新增商品成功")
}

func adminPhysicalProductUpdateHandler(w http.ResponseWriter, r *http.Request) {
	var req physicalProductRequest
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.ID <= 0 {
		sendError(w, "商品ID不能为空", 400)
		return
	}
	price, err := parseMoneyAmount(req.Price)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	if req.Stock < 0 {
		sendError(w, "库存不能为负数", 400)
		return
	}
	imagesJSON, err := encodeStringJSONList(req.Images)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	result, err := db.ExecContext(r.Context(), `UPDATE lc_study_physical_product
		SET name = ?, description = ?, price = ?, stock = ?, status = ?, images_json = ?
		WHERE id = ?`,
		CleanStr(req.Name), CleanStr(req.Description), price.StringFixed(2), req.Stock, req.Status, imagesJSON, req.ID)
	if err != nil {
		sendError(w, "更新商品失败", 500)
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		sendError(w, "商品不存在", 404)
		return
	}
	sendSuccess(w, nil, "更新商品成功")
}

func adminPhysicalProductDeleteHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids" validate:"required,min=1"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	query := "DELETE FROM lc_study_physical_product WHERE id IN (" + SQLPlaceholders(len(req.IDs)) + ")"
	if _, err := db.ExecContext(r.Context(), query, Int64SliceToArgs(req.IDs)...); err != nil {
		sendError(w, "删除商品失败", 500)
		return
	}
	sendSuccess(w, nil, "删除商品成功")
}

func adminPhysicalProductUploadHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 60<<20)
	if err := r.ParseMultipartForm(60 << 20); err != nil {
		sendError(w, "文件大小超出限制或请求格式错误", 400)
		return
	}
	form := r.MultipartForm
	if form == nil || form.File == nil {
		sendError(w, "未找到上传文件", 400)
		return
	}
	fileHeaders := form.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = form.File["file"]
	}
	if len(fileHeaders) == 0 {
		sendError(w, "未找到上传文件", 400)
		return
	}
	if len(fileHeaders) > 9 {
		sendError(w, "一次最多上传 9 张图片", 400)
		return
	}

	uploadDir := filepath.Clean("./uploads/physical_mall")
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		sendError(w, "创建上传目录失败", 500)
		return
	}

	type uploadResult struct {
		Index    int    `json:"index"`
		Filename string `json:"filename"`
		Path     string `json:"path"`
		OK       bool   `json:"ok"`
		Err      string `json:"err,omitempty"`
	}
	results := make([]uploadResult, 0, len(fileHeaders))
	paths := make([]string, 0, len(fileHeaders))
	for i, header := range fileHeaders {
		file, err := header.Open()
		if err != nil {
			results = append(results, uploadResult{Index: i, Filename: header.Filename, OK: false, Err: "无法读取文件"})
			continue
		}
		encoded, ext, err := ProcessImageEx(file, ImageOption{
			MaxSize: 5 << 20,
			Allowed: []string{
				"image/jpeg",
				"image/png",
				"image/webp",
			},
			MaxDim: 1600,
		})
		_ = file.Close()
		if err != nil {
			results = append(results, uploadResult{Index: i, Filename: header.Filename, OK: false, Err: err.Error()})
			continue
		}
		filename := fmt.Sprintf("%d_%d%s", time.Now().UnixNano(), i, ext)
		dstPath := filepath.Clean(filepath.Join(uploadDir, filename))
		if !strings.HasPrefix(dstPath, uploadDir+string(os.PathSeparator)) {
			results = append(results, uploadResult{Index: i, Filename: header.Filename, OK: false, Err: "非法的文件路径"})
			continue
		}
		if err := os.WriteFile(dstPath, encoded, 0644); err != nil {
			results = append(results, uploadResult{Index: i, Filename: header.Filename, OK: false, Err: "保存文件失败"})
			continue
		}
		urlPath := "/uploads/physical_mall/" + filename
		paths = append(paths, urlPath)
		results = append(results, uploadResult{Index: i, Filename: header.Filename, Path: urlPath, OK: true})
	}
	sendSuccess(w, map[string]interface{}{
		"paths":    paths,
		"results":  results,
		"uploaded": len(paths),
		"total":    len(fileHeaders),
	}, "上传完成")
}

func queryPhysicalOrders(ctx context.Context, where string, args []interface{}, pageSize, offset int) ([]physicalOrderRow, int, error) {
	var rows []physicalOrderRow
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, pageSize, offset)
	err := db.SelectContext(ctx, &rows, `SELECT id, order_no, uid, product_id, product_name, product_image, quantity,
		unit_price, original_amount, pay_amount, paid_amount, price_edited, status,
		consignee, address, phone, remark, express_company, tracking_no, admin_remark,
		after_sale_type, after_sale_reason, after_sale_status, after_sale_reply, refund_amount,
		DATE_FORMAT(paid_at, '%Y-%m-%d %H:%i:%s') AS paid_at,
		DATE_FORMAT(shipped_at, '%Y-%m-%d %H:%i:%s') AS shipped_at,
		DATE_FORMAT(completed_at, '%Y-%m-%d %H:%i:%s') AS completed_at,
		DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
		DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_physical_order `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if err := db.GetContext(ctx, &total, "SELECT COUNT(*) FROM lc_study_physical_order "+where, args...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func adminPhysicalOrderListHandler(w http.ResponseWriter, r *http.Request) {
	_, pageSize, offset := getPageParams(r)
	keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))

	where := "WHERE 1=1"
	args := []interface{}{}
	if keyword != "" {
		where += " AND (order_no LIKE ? OR product_name LIKE ? OR consignee LIKE ? OR phone LIKE ?)"
		kw := "%" + keyword + "%"
		args = append(args, kw, kw, kw, kw)
	}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	rows, total, err := queryPhysicalOrders(r.Context(), where, args, pageSize, offset)
	if err != nil {
		sendError(w, "查询订单失败", 500)
		return
	}
	records := make([]physicalOrderResp, 0, len(rows))
	for _, row := range rows {
		records = append(records, physicalOrderToResp(row))
	}
	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "查询成功")
}

func userPhysicalOrderListHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)
	_, pageSize, offset := getPageParams(r)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	where := "WHERE uid = ?"
	args := []interface{}{uid}
	if status != "" {
		where += " AND status = ?"
		args = append(args, status)
	}
	rows, total, err := queryPhysicalOrders(r.Context(), where, args, pageSize, offset)
	if err != nil {
		sendError(w, "查询订单失败", 500)
		return
	}
	records := make([]physicalOrderResp, 0, len(rows))
	for _, row := range rows {
		records = append(records, physicalOrderToResp(row))
	}
	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "查询成功")
}

func userPhysicalCreateOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProductID int64  `json:"product_id" validate:"required,gt=0"`
		Quantity  int    `json:"quantity" validate:"required,gt=0"`
		Consignee string `json:"consignee" validate:"required,max=60"`
		Address   string `json:"address" validate:"required,max=255"`
		Phone     string `json:"phone" validate:"required,max=30"`
		Remark    string `json:"remark" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.Quantity > 999 {
		sendError(w, "购买数量不能超过 999", 400)
		return
	}

	uid := mustGetUID(r)
	var createdOrderNo string
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var product physicalProductRow
		if err := tx.Get(&product, `SELECT id, name, description, price, stock, status, images_json, sales,
			DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
			DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
			FROM lc_study_physical_product WHERE id = ? FOR UPDATE`, req.ProductID); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("商品不存在")
			}
			return err
		}
		if product.Status != physicalMallProductStatusOn {
			return fmt.Errorf("商品已下架")
		}
		if product.Stock < req.Quantity {
			return fmt.Errorf("库存不足")
		}
		unitPrice, err := decimal.NewFromString(product.Price)
		if err != nil {
			return fmt.Errorf("商品价格异常")
		}
		amount := unitPrice.Mul(decimal.NewFromInt(int64(req.Quantity))).Round(2)
		images := decodeStringJSONList(SafeStr(product.ImagesJSON))
		productImage := ""
		if len(images) > 0 {
			productImage = images[0]
		}
		orderNo := GenerateOrderID()
		now := time.Now().Format("2006-01-02 15:04:05")

		var moneyStr string
		if err := tx.Get(&moneyStr, "SELECT money FROM lc_study_user WHERE uid = ? FOR UPDATE", uid); err != nil {
			return fmt.Errorf("用户余额查询失败")
		}
		money, _ := decimal.NewFromString(moneyStr)
		if money.LessThan(amount) {
			return fmt.Errorf("余额不足")
		}
		res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", amount.StringFixed(2), uid, amount.StringFixed(2))
		if err != nil {
			return fmt.Errorf("扣费失败")
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("余额不足")
		}
		var newMoneyStr string
		if err := tx.Get(&newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", uid); err != nil {
			return fmt.Errorf("余额查询失败")
		}
		newMoney, _ := decimal.NewFromString(newMoneyStr)
		if err := insertPhysicalMallLogTx(tx, LogEntry{
			Title:           "实物商城下单",
			Content:         fmt.Sprintf("购买实物商品：%s，订单号：%s，数量：%d，扣除金额：-%s", product.Name, orderNo, req.Quantity, amount.StringFixed(2)),
			OperationTime:   time.Now(),
			ConsumeAmount:   amount.Neg(),
			RemainingAmount: newMoney,
			UID:             uid,
		}); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO lc_study_physical_order
			(order_no, uid, product_id, product_name, product_image, quantity, unit_price, original_amount, pay_amount, paid_amount,
			 price_edited, status, consignee, address, phone, remark, paid_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
			orderNo, uid, product.ID, product.Name, productImage, req.Quantity,
			unitPrice.StringFixed(2), amount.StringFixed(2), amount.StringFixed(2), amount.StringFixed(2),
			physicalMallOrderStatusPendingShip, CleanStr(req.Consignee), CleanStr(req.Address), CleanStr(req.Phone), CleanStr(req.Remark), now); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE lc_study_physical_product SET stock = stock - ?, sales = sales + ? WHERE id = ?", req.Quantity, req.Quantity, product.ID); err != nil {
			return err
		}
		createdOrderNo = orderNo
		return nil
	})
	if err != nil {
		code := 500
		if strings.Contains(err.Error(), "余额不足") {
			code = 402
		} else if strings.Contains(err.Error(), "库存不足") || strings.Contains(err.Error(), "商品") {
			code = 400
		}
		sendError(w, err.Error(), code)
		return
	}
	sendSuccess(w, map[string]interface{}{"order_no": createdOrderNo}, "下单成功")
}

func userPhysicalPreOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProductID int64  `json:"product_id" validate:"required,gt=0"`
		Quantity  int    `json:"quantity" validate:"required,gt=0"`
		Consignee string `json:"consignee" validate:"required,max=60"`
		Address   string `json:"address" validate:"required,max=255"`
		Phone     string `json:"phone" validate:"required,max=30"`
		Remark    string `json:"remark" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.Quantity > 999 {
		sendError(w, "购买数量不能超过 999", 400)
		return
	}

	uid := mustGetUID(r)
	var orderNo string
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var product physicalProductRow
		if err := tx.Get(&product, `SELECT id, name, description, price, stock, status, images_json, sales,
			DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
			DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
			FROM lc_study_physical_product WHERE id = ? FOR UPDATE`, req.ProductID); err != nil {
			if err == sql.ErrNoRows {
				return fmt.Errorf("商品不存在")
			}
			return err
		}
		if product.Status != physicalMallProductStatusOn {
			return fmt.Errorf("商品已下架")
		}
		if product.Stock < req.Quantity {
			return fmt.Errorf("库存不足")
		}
		unitPrice, err := decimal.NewFromString(product.Price)
		if err != nil {
			return fmt.Errorf("商品价格异常")
		}
		amount := unitPrice.Mul(decimal.NewFromInt(int64(req.Quantity))).Round(2)
		images := decodeStringJSONList(SafeStr(product.ImagesJSON))
		productImage := ""
		if len(images) > 0 {
			productImage = images[0]
		}
		orderNo = GenerateOrderID()
		if _, err := tx.Exec(`INSERT INTO lc_study_physical_order
			(order_no, uid, product_id, product_name, product_image, quantity, unit_price, original_amount, pay_amount, paid_amount,
			 price_edited, status, consignee, address, phone, remark)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, ?, ?, ?)`,
			orderNo, uid, product.ID, product.Name, productImage, req.Quantity,
			unitPrice.StringFixed(2), amount.StringFixed(2), amount.StringFixed(2),
			physicalMallOrderStatusPendingPay, CleanStr(req.Consignee), CleanStr(req.Address), CleanStr(req.Phone), CleanStr(req.Remark)); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, map[string]interface{}{"order_no": orderNo}, "已提交，等待管理员改价")
}

func userPhysicalPayOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo string `json:"order_no" validate:"required"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	uid := mustGetUID(r)
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if order.UID != uid {
			return fmt.Errorf("订单不存在")
		}
		if order.Status != physicalMallOrderStatusPendingPay {
			return fmt.Errorf("当前订单无需支付")
		}
		payAmount, _ := decimal.NewFromString(order.PayAmount)
		if !payAmount.IsPositive() {
			return fmt.Errorf("订单金额异常")
		}

		var productStock int
		if err := tx.Get(&productStock, "SELECT stock FROM lc_study_physical_product WHERE id = ? FOR UPDATE", order.ProductID); err != nil {
			return fmt.Errorf("商品不存在")
		}
		if productStock < order.Quantity {
			return fmt.Errorf("库存不足")
		}

		var moneyStr string
		if err := tx.Get(&moneyStr, "SELECT money FROM lc_study_user WHERE uid = ? FOR UPDATE", uid); err != nil {
			return fmt.Errorf("用户余额查询失败")
		}
		money, _ := decimal.NewFromString(moneyStr)
		if money.LessThan(payAmount) {
			return fmt.Errorf("余额不足")
		}
		res, err := tx.Exec("UPDATE lc_study_user SET money = money - ? WHERE uid = ? AND money >= ?", payAmount.StringFixed(2), uid, payAmount.StringFixed(2))
		if err != nil {
			return fmt.Errorf("扣费失败")
		}
		affected, _ := res.RowsAffected()
		if affected == 0 {
			return fmt.Errorf("余额不足")
		}
		var newMoneyStr string
		if err := tx.Get(&newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", uid); err != nil {
			return fmt.Errorf("余额查询失败")
		}
		newMoney, _ := decimal.NewFromString(newMoneyStr)
		if err := insertPhysicalMallLogTx(tx, LogEntry{
			Title:           "实物商城支付",
			Content:         fmt.Sprintf("支付改价订单：%s，商品：%s，扣除金额：-%s", order.OrderNo, order.ProductName, payAmount.StringFixed(2)),
			OperationTime:   time.Now(),
			ConsumeAmount:   payAmount.Neg(),
			RemainingAmount: newMoney,
			UID:             uid,
		}); err != nil {
			return err
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		if _, err := tx.Exec(`UPDATE lc_study_physical_order
			SET status = ?, paid_amount = ?, paid_at = ?
			WHERE order_no = ?`,
			physicalMallOrderStatusPendingShip, payAmount.StringFixed(2), now, order.OrderNo); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE lc_study_physical_product SET stock = stock - ?, sales = sales + ? WHERE id = ?", order.Quantity, order.Quantity, order.ProductID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		code := 500
		if strings.Contains(err.Error(), "余额不足") {
			code = 402
		} else if strings.Contains(err.Error(), "库存不足") || strings.Contains(err.Error(), "订单") {
			code = 400
		}
		sendError(w, err.Error(), code)
		return
	}
	sendSuccess(w, nil, "支付成功")
}

func getPhysicalOrderForUpdate(tx *sqlx.Tx, orderNo string, out *physicalOrderRow) error {
	orderNo = strings.TrimSpace(orderNo)
	if orderNo == "" {
		return fmt.Errorf("订单号不能为空")
	}
	err := tx.Get(out, `SELECT id, order_no, uid, product_id, product_name, product_image, quantity,
		unit_price, original_amount, pay_amount, paid_amount, price_edited, status,
		consignee, address, phone, remark, express_company, tracking_no, admin_remark,
		after_sale_type, after_sale_reason, after_sale_status, after_sale_reply, refund_amount,
		DATE_FORMAT(paid_at, '%Y-%m-%d %H:%i:%s') AS paid_at,
		DATE_FORMAT(shipped_at, '%Y-%m-%d %H:%i:%s') AS shipped_at,
		DATE_FORMAT(completed_at, '%Y-%m-%d %H:%i:%s') AS completed_at,
		DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
		DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_physical_order WHERE order_no = ? FOR UPDATE`, orderNo)
	if err == sql.ErrNoRows {
		return fmt.Errorf("订单不存在")
	}
	return err
}

func adminPhysicalAdjustPriceHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo     string `json:"order_no" validate:"required"`
		PayAmount   string `json:"pay_amount" validate:"required"`
		AdminRemark string `json:"admin_remark" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	amount, err := parseMoneyAmount(req.PayAmount)
	if err != nil || !amount.IsPositive() {
		sendError(w, "改价金额必须大于 0", 400)
		return
	}
	err = RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if order.Status != physicalMallOrderStatusPendingPay {
			return fmt.Errorf("只有待改价订单可以改价")
		}
		_, err := tx.Exec(`UPDATE lc_study_physical_order
			SET pay_amount = ?, price_edited = 1, admin_remark = ?
			WHERE order_no = ?`,
			amount.StringFixed(2), CleanStr(req.AdminRemark), order.OrderNo)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "改价成功")
}

func adminPhysicalShipOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo        string `json:"order_no" validate:"required"`
		ExpressCompany string `json:"express_company" validate:"max=120"`
		TrackingNo     string `json:"tracking_no" validate:"required,max=120"`
		AdminRemark    string `json:"admin_remark" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if order.Status != physicalMallOrderStatusPendingShip {
			return fmt.Errorf("只有待发货订单可以发货")
		}
		now := time.Now().Format("2006-01-02 15:04:05")
		_, err := tx.Exec(`UPDATE lc_study_physical_order
			SET status = ?, express_company = ?, tracking_no = ?, admin_remark = ?, shipped_at = ?
			WHERE order_no = ?`,
			physicalMallOrderStatusShipped, CleanStr(req.ExpressCompany), CleanStr(req.TrackingNo), CleanStr(req.AdminRemark), now, order.OrderNo)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "发货成功")
}

func adminPhysicalUpdateOrderStatusHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo     string `json:"order_no" validate:"required"`
		Status      string `json:"status" validate:"required"`
		AdminRemark string `json:"admin_remark" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	switch req.Status {
	case physicalMallOrderStatusCompleted, physicalMallOrderStatusRejected, physicalMallOrderStatusClosed:
	default:
		sendError(w, "状态不支持", 400)
		return
	}
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if req.Status == physicalMallOrderStatusRejected {
			if order.Status != physicalMallOrderStatusPendingPay && order.Status != physicalMallOrderStatusPendingShip {
				return fmt.Errorf("当前状态不能驳回")
			}
			if order.Status == physicalMallOrderStatusPendingShip {
				if err := refundPhysicalOrderTx(tx, order, "实物订单驳回退款", CleanStr(req.AdminRemark)); err != nil {
					return err
				}
			}
		}
		completedAtSQL := "completed_at"
		args := []interface{}{req.Status, CleanStr(req.AdminRemark)}
		if req.Status == physicalMallOrderStatusCompleted {
			completedAtSQL = "?"
			args = append(args, time.Now().Format("2006-01-02 15:04:05"))
		}
		args = append(args, order.OrderNo)
		_, err := tx.Exec(`UPDATE lc_study_physical_order SET status = ?, admin_remark = ?, completed_at = `+completedAtSQL+` WHERE order_no = ?`, args...)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "更新成功")
}

func adminPhysicalDeleteOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo string `json:"order_no" validate:"required"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		switch order.Status {
		case physicalMallOrderStatusPendingPay, physicalMallOrderStatusRejected, physicalMallOrderStatusRefunded, physicalMallOrderStatusClosed:
		default:
			return fmt.Errorf("已付款订单请先驳回、退款或关闭后再删除")
		}
		_, err := tx.Exec("DELETE FROM lc_study_physical_order WHERE order_no = ?", order.OrderNo)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "删除订单成功")
}

func userPhysicalAfterSaleHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo string `json:"order_no" validate:"required"`
		Type    string `json:"type" validate:"required"`
		Reason  string `json:"reason" validate:"required,max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.Type != "refund" && req.Type != "return" {
		sendError(w, "售后类型不支持", 400)
		return
	}
	uid := mustGetUID(r)
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if order.UID != uid {
			return fmt.Errorf("订单不存在")
		}
		if strings.TrimSpace(order.AfterSaleStatus) != "" {
			return fmt.Errorf("该订单已有售后记录")
		}
		allowedRefund := req.Type == "refund" && (order.Status == physicalMallOrderStatusPendingShip || order.Status == physicalMallOrderStatusShipped)
		allowedReturn := req.Type == "return" && (order.Status == physicalMallOrderStatusShipped || order.Status == physicalMallOrderStatusCompleted)
		if !allowedRefund && !allowedReturn {
			return fmt.Errorf("当前订单无法申请售后")
		}
		nextStatus := physicalMallOrderStatusRefunding
		if req.Type == "return" {
			nextStatus = physicalMallOrderStatusReturnReq
		}
		_, err := tx.Exec(`UPDATE lc_study_physical_order
			SET status = ?, after_sale_type = ?, after_sale_reason = ?, after_sale_status = 'pending', after_sale_reply = ''
			WHERE order_no = ?`,
			nextStatus, req.Type, CleanStr(req.Reason), order.OrderNo)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "售后申请已提交")
}

func adminPhysicalAuditAfterSaleHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderNo      string `json:"order_no" validate:"required"`
		Action       string `json:"action" validate:"required"`
		RefundAmount string `json:"refund_amount"`
		Reply        string `json:"reply" validate:"max=500"`
	}
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	if req.Action != "approve" && req.Action != "reject" {
		sendError(w, "审核动作不支持", 400)
		return
	}
	err := RunInTransactionCtx(r.Context(), func(tx *sqlx.Tx) error {
		var order physicalOrderRow
		if err := getPhysicalOrderForUpdate(tx, req.OrderNo, &order); err != nil {
			return err
		}
		if order.AfterSaleStatus != "pending" {
			return fmt.Errorf("没有待处理售后申请")
		}
		if req.Action == "reject" {
			restoreStatus := physicalMallOrderStatusShipped
			if strings.TrimSpace(order.TrackingNo) == "" {
				restoreStatus = physicalMallOrderStatusPendingShip
			}
			_, err := tx.Exec(`UPDATE lc_study_physical_order
				SET status = ?, after_sale_status = 'rejected', after_sale_reply = ?
				WHERE order_no = ?`, restoreStatus, CleanStr(req.Reply), order.OrderNo)
			return err
		}

		refundAmount := decimal.Zero
		if strings.TrimSpace(req.RefundAmount) == "" {
			refundAmount, _ = decimal.NewFromString(order.PaidAmount)
		} else {
			parsed, err := parseMoneyAmount(req.RefundAmount)
			if err != nil {
				return err
			}
			refundAmount = parsed
		}
		paidAmount, _ := decimal.NewFromString(order.PaidAmount)
		if refundAmount.GreaterThan(paidAmount) {
			return fmt.Errorf("退款金额不能大于已付金额")
		}
		if refundAmount.IsPositive() {
			if err := refundPhysicalOrderAmountTx(tx, order, refundAmount, "实物商城售后退款", CleanStr(req.Reply)); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`UPDATE lc_study_physical_order
			SET status = ?, after_sale_status = 'approved', after_sale_reply = ?, refund_amount = ?
			WHERE order_no = ?`,
			physicalMallOrderStatusRefunded, CleanStr(req.Reply), refundAmount.StringFixed(2), order.OrderNo)
		return err
	})
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	sendSuccess(w, nil, "售后审核完成")
}

func refundPhysicalOrderTx(tx *sqlx.Tx, order physicalOrderRow, title, remark string) error {
	paidAmount, _ := decimal.NewFromString(order.PaidAmount)
	if !paidAmount.IsPositive() {
		return nil
	}
	return refundPhysicalOrderAmountTx(tx, order, paidAmount, title, remark)
}

func refundPhysicalOrderAmountTx(tx *sqlx.Tx, order physicalOrderRow, amount decimal.Decimal, title, remark string) error {
	if !amount.IsPositive() {
		return nil
	}
	if _, err := tx.Exec("UPDATE lc_study_user SET money = money + ? WHERE uid = ?", amount.StringFixed(2), order.UID); err != nil {
		return fmt.Errorf("退款失败")
	}
	var newMoneyStr string
	if err := tx.Get(&newMoneyStr, "SELECT money FROM lc_study_user WHERE uid = ?", order.UID); err != nil {
		return fmt.Errorf("余额查询失败")
	}
	newMoney, _ := decimal.NewFromString(newMoneyStr)
	content := fmt.Sprintf("订单号：%s，商品：%s，退款金额：+%s", order.OrderNo, order.ProductName, amount.StringFixed(2))
	if remark != "" {
		content += "，备注：" + remark
	}
	return insertPhysicalMallLogTx(tx, LogEntry{
		Title:           title,
		Content:         content,
		OperationTime:   time.Now(),
		ConsumeAmount:   amount,
		RemainingAmount: newMoney,
		UID:             order.UID,
	})
}

func insertPhysicalMallLogTx(tx *sqlx.Tx, entry LogEntry) error {
	_, err := tx.Exec("INSERT INTO lc_study_logs (title, content, operation_time, consume_amount, remaining_amount, uid) VALUES (?, ?, ?, ?, ?, ?)",
		entry.Title,
		entry.Content,
		entry.OperationTime.Format("2006-01-02 15:04:05"),
		entry.ConsumeAmount.StringFixed(4),
		entry.RemainingAmount.StringFixed(4),
		entry.UID,
	)
	return err
}
