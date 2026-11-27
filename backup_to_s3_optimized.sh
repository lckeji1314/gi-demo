#!/bin/bash
# 优化的数据库备份脚本 - 排除日志表 + S3 保留最新 3 份

DATE=$(date +%Y%m%d_%H%M%S)
BACKUP_DIR="/www/backup"
DB_NAME="lc_shujuku"
DB_USER="root"
DB_PASS="你的数据库密码"  # ⚠️ 改成实际密码
S3_BUCKET="你的S3桶名称"  # ⚠️ 从宝塔界面复制，格式如: my-bucket-name
S3_REGION="your-region"    # ⚠️ S3 区域，如: us-east-1 或 ap-southeast-1

mkdir -p ${BACKUP_DIR}

echo "[$(date)] 开始备份数据库 ${DB_NAME}（排除日志表）..."

# 获取所有表名，排除日志表
TABLES=$(mysql -u${DB_USER} -p${DB_PASS} -N -e "
SELECT GROUP_CONCAT(table_name SEPARATOR ' ')
FROM information_schema.tables
WHERE table_schema = '${DB_NAME}'
  AND table_name != 'lc_study_order_logs'
")

if [ -z "$TABLES" ]; then
    echo "[$(date)] 错误: 未找到可备份的表"
    exit 1
fi

# 备份到本地临时文件
BACKUP_FILE="${BACKUP_DIR}/mysql_${DB_NAME}_${DATE}.sql.gz"
mysqldump -u${DB_USER} -p${DB_PASS} \
  --single-transaction \
  --quick \
  --lock-tables=false \
  --default-character-set=utf8mb4 \
  ${DB_NAME} ${TABLES} 2>/dev/null \
  | gzip > ${BACKUP_FILE}

if [ $? -ne 0 ]; then
    echo "[$(date)] 备份失败"
    exit 1
fi

BACKUP_SIZE=$(du -sh ${BACKUP_FILE} | cut -f1)
echo "[$(date)] 本地备份完成: ${BACKUP_FILE} (大小: ${BACKUP_SIZE})"

# 上传到 S3
echo "[$(date)] 开始上传到 S3..."
aws s3 cp ${BACKUP_FILE} s3://${S3_BUCKET}/database/ --region ${S3_REGION}

if [ $? -eq 0 ]; then
    echo "[$(date)] S3 上传成功"
    # 删除本地临时文件（云端已保存）
    rm -f ${BACKUP_FILE}
else
    echo "[$(date)] S3 上传失败，保留本地文件"
    exit 1
fi

# 保留 S3 上最新的 3 份备份，删除旧的
echo "[$(date)] 清理 S3 旧备份，保留最新 3 份..."

# 获取所有备份文件，按时间排序，删除第 4 份及以后的
aws s3 ls s3://${S3_BUCKET}/database/ --region ${S3_REGION} | \
    grep "mysql_${DB_NAME}_" | \
    awk '{print $4}' | \
    sort -r | \
    tail -n +4 | \
    while read old_file; do
        aws s3 rm s3://${S3_BUCKET}/database/${old_file} --region ${S3_REGION}
        echo "[$(date)] 已删除旧备份: ${old_file}"
    done

echo "[$(date)] 备份任务完成"
