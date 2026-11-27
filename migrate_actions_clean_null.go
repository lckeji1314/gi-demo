//go:build ignore

// Standalone maintenance command: go run migrate_actions_clean_null.go
package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"

	_ "github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
)

// 清理 JSON 数组中的 NULL 值
func cleanNullFromArray(arr []interface{}) []interface{} {
	result := []interface{}{}
	for _, item := range arr {
		if item != nil && item != "" {
			result = append(result, item)
		}
	}
	return result
}

func main() {
	// 加载环境变量
	godotenv.Load()

	dbHost := os.Getenv("DB_HOST")
	dbPort := os.Getenv("DB_PORT")
	dbUser := os.Getenv("DB_USER")
	dbPass := os.Getenv("DB_PASSWORD")
	dbName := os.Getenv("DB_NAME")

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&charset=utf8mb4",
		dbUser, dbPass, dbHost, dbPort, dbName)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Fatal("数据库连接失败:", err)
	}
	defer db.Close()

	// ==================== 清理分类表 ====================
	log.Println("开始清理分类表 NULL 值...")

	rows, err := db.Query("SELECT id, required_actions FROM lc_study_category WHERE required_actions IS NOT NULL")
	if err != nil {
		log.Fatal("查询分类失败:", err)
	}
	defer rows.Close()

	categoryCount := 0
	for rows.Next() {
		var id int64
		var requiredActionsStr string

		if err := rows.Scan(&id, &requiredActionsStr); err != nil {
			log.Println("扫描行失败:", err)
			continue
		}

		var data struct {
			Actions []interface{} `json:"actions"`
		}

		if err := json.Unmarshal([]byte(requiredActionsStr), &data); err != nil {
			log.Printf("分类 ID %d JSON 解析失败: %v\n", id, err)
			continue
		}

		// 清理 NULL
		cleanedActions := cleanNullFromArray(data.Actions)

		// 重新构造 JSON
		newData := map[string]interface{}{
			"actions": cleanedActions,
		}
		newJSON, _ := json.Marshal(newData)

		// 更新数据库
		_, err = db.Exec("UPDATE lc_study_category SET required_actions = ? WHERE id = ?", newJSON, id)
		if err != nil {
			log.Printf("更新分类 ID %d 失败: %v\n", id, err)
			continue
		}

		categoryCount++
	}

	log.Printf("分类表清理完成，共处理 %d 条记录\n", categoryCount)

	// ==================== 清理商品表 ====================
	log.Println("开始清理商品表 NULL 值...")

	rows2, err := db.Query("SELECT cid, actions_config FROM lc_study_class WHERE actions_config IS NOT NULL")
	if err != nil {
		log.Fatal("查询商品失败:", err)
	}
	defer rows2.Close()

	classCount := 0
	for rows2.Next() {
		var cid int64
		var actionsConfigStr string

		if err := rows2.Scan(&cid, &actionsConfigStr); err != nil {
			log.Println("扫描行失败:", err)
			continue
		}

		var data struct {
			EnabledActions []interface{}          `json:"enabled_actions"`
			ActionSettings map[string]interface{} `json:"action_settings"`
		}

		if err := json.Unmarshal([]byte(actionsConfigStr), &data); err != nil {
			log.Printf("商品 CID %d JSON 解析失败: %v\n", cid, err)
			continue
		}

		// 清理 NULL
		cleanedActions := cleanNullFromArray(data.EnabledActions)

		// 重新构造 JSON
		newData := map[string]interface{}{
			"enabled_actions": cleanedActions,
			"action_settings": data.ActionSettings,
		}
		newJSON, _ := json.Marshal(newData)

		// 更新数据库
		_, err = db.Exec("UPDATE lc_study_class SET actions_config = ? WHERE cid = ?", newJSON, cid)
		if err != nil {
			log.Printf("更新商品 CID %d 失败: %v\n", cid, err)
			continue
		}

		classCount++
	}

	log.Printf("商品表清理完成，共处理 %d 条记录\n", classCount)
	log.Println("✅ 数据迁移完成！")
}
