#!/bin/bash
# 优化的数据库备份脚本 - 排除大日志表
# 使用方法：
# 1. 修改下面的数据库密码
# 2. 上传到服务器 /www/server/cron/backup_optimized.sh
# 3. chmod +x /www/server/cron/backup_optimized.sh
# 4. 在宝塔面板添加 Shell 脚本定时任务，路径填这个脚本

DATE=$(date +%Y%m%d_%H%M%S)
BACKUP_DIR="/www/backup"
DB_NAME="lc_shujuku"
DB_USER="root"
DB_PASS="你的数据库密码"  # ⚠️ 修改为实际密码

# 创建备份目录
mkdir -p ${BACKUP_DIR}

echo "[$(date)] 开始备份数据库 ${DB_NAME}（排除日志表）..."

# 获取所有表，排除 lc_study_order_logs
TABLES=$(mysql -u${DB_USER} -p${DB_PASS} -N -e "
SELECT GROUP_CONCAT(table_name SEPARATOR ' ')
FROM information_schema.tables
WHERE table_schema = '${DB_NAME}'
  AND table_name != 'lc_study_order_logs'
")

if [ -z "$TABLES" ]; then
    echo "[$(date)] 错误: 未找到可备份的表" | tee -a ${BACKUP_DIR}/backup.log
    exit 1
fi

# 备份主要表（排除日志表）
mysqldump -u${DB_USER} -p${DB_PASS} \
  --single-transaction \
  --quick \
  --lock-tables=false \
  --default-character-set=utf8mb4 \
  ${DB_NAME} ${TABLES} 2>/dev/null \
  | gzip > ${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz

if [ $? -eq 0 ]; then
    echo "[$(date)] 主表备份完成" | tee -a ${BACKUP_DIR}/backup.log
else
    echo "[$(date)] 主表备份失败" | tee -a ${BACKUP_DIR}/backup.log
    exit 1
fi

# 只备份日志表最近 7 天的数据（可选）
echo "[$(date)] 开始备份最近 7 天的日志..."
mysql -u${DB_USER} -p${DB_PASS} ${DB_NAME} -N -e "
SELECT id, oid, uid, remarks, created_at
FROM lc_study_order_logs
WHERE created_at >= DATE_SUB(NOW(), INTERVAL 7 DAY)
" 2>/dev/null | gzip > ${BACKUP_DIR}/mysql_logs_recent_${DATE}.csv.gz

# 删除 7 天前的备份文件
find ${BACKUP_DIR} -name "mysql_*.gz" -mtime +7 -delete 2>/dev/null

# 记录备份信息
BACKUP_SIZE=$(du -sh ${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz 2>/dev/null | cut -f1)
echo "[$(date)] 备份完成: ${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz (大小: ${BACKUP_SIZE})" | tee -a ${BACKUP_DIR}/backup.log

# 检查备份文件完整性
if [ -f "${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz" ]; then
    gunzip -t ${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz 2>/dev/null
    if [ $? -eq 0 ]; then
        echo "[$(date)] 备份文件完整性校验通过" | tee -a ${BACKUP_DIR}/backup.log
    else
        echo "[$(date)] 警告: 备份文件可能损坏" | tee -a ${BACKUP_DIR}/backup.log
    fi
fi

echo "[$(date)] 备份任务结束"
