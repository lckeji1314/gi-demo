package main

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

var xtBillingNames = map[int]string{1: "按公里", 2: "按次数", 3: "按学期"}

func xtOrderLogInfo(row xtOrderRow) string {
	parts := []string{fmt.Sprintf("订单 #%d", row.ID), "项目：" + firstNonEmpty(row.ProjectName, row.ProjectID, "—"), "账号：" + firstNonEmpty(row.Account, "—")}
	if row.School != "" {
		parts = append(parts, "学校："+row.School)
	}
	return strings.Join(parts, "；")
}

func xtPurchaseLog(row xtOrderRow, form xtForm, amount decimal.Decimal) string {
	parts := []string{xtOrderLogInfo(row), "计费：" + xtBillingNames[row.BillingMethod], fmt.Sprintf("跑步：%d 次，每次 %s km", form.Count, form.Distance.String())}
	if form.PlanName != "" {
		parts = append(parts, "计划："+form.PlanName)
	}
	if form.StartDate != "" {
		parts = append(parts, "开始："+form.StartDate)
	}
	parts = append(parts, "预扣：¥"+amount.String())
	return strings.Join(parts, "；")
}

func xtAppendLog(row xtOrderRow, before, target int, amount decimal.Decimal, action string) string {
	return fmt.Sprintf("%s；计费：%s；追加：%d 次（%d → %d 次）；%s：¥%s", xtOrderLogInfo(row), xtBillingNames[row.BillingMethod], target-before, before, target, action, amount.String())
}

func xtActivationLog(id int64, p xtProject, form xtForm, amount decimal.Decimal, action string) string {
	parts := []string{fmt.Sprintf("开通记录 #%d", id), "项目：" + p.Name, "账号：" + form.Account}
	if form.School != "" {
		parts = append(parts, "学校："+form.School)
	}
	parts = append(parts, action+"：¥"+amount.String())
	return strings.Join(parts, "；")
}
