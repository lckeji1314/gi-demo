package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	json "github.com/json-iterator/go"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

func registerHandlerPuzzle(w http.ResponseWriter, r *http.Request) {
	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		sendError(w, "请求格式错误", 400)
		return
	}

	req.Nickname = strings.TrimSpace(req.Nickname)
	req.Username = strings.TrimSpace(req.Username)
	req.InviteCode = strings.TrimSpace(req.InviteCode)
	if req.Nickname == "" || req.Username == "" || req.Password == "" || req.InviteCode == "" {
		sendError(w, "参数不能为空", 400)
		return
	}
	if n := utf8.RuneCountInString(req.Username); n < 3 || n > 20 {
		sendError(w, "账号长度需在 3 到 20 位", 400)
		return
	}
	if strings.ContainsAny(req.Username, " \t\r\n") {
		sendError(w, "账号不能包含空格", 400)
		return
	}
	if len(req.Nickname) > 20 {
		sendError(w, "昵称长度不能超过 20 个字符", 400)
		return
	}

	clientIP := getClientIPBestEffort(r)
	if regIPCache.Get(clientIP) != nil {
		sendError(w, "当前 IP 今日已注册过账号，请勿频繁操作", 400)
		return
	}

	// 支持多种验证码模式
	if err := consumeCaptchaTicket(req.CaptchaTicket, "register", r); err != nil {
		sendError(w, err.Error(), 400)
		return
	}

	inviteRegEnabled, configErr := GetConfigFromDB("agent_invite_reg")
	if configErr == nil && inviteRegEnabled != "1" {
		sendError(w, "邀请码注册未开启", 400)
		return
	}

	var inviteInfo struct {
		UID      int64   `db:"uid"`
		Addprice string  `db:"addprice"`
		Yqprice  *string `db:"yqprice"`
	}
	err := db.Get(&inviteInfo, "SELECT uid, COALESCE(addprice, '') AS addprice, yqprice FROM lc_study_user WHERE yqm = ? LIMIT 1", req.InviteCode)
	if err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "邀请码不存在", 400)
			return
		}
		sendError(w, "查询邀请码失败", 500)
		return
	}
	addpriceVal := ""
	if inviteInfo.Yqprice != nil && *inviteInfo.Yqprice != "" {
		addpriceVal = CleanStr(*inviteInfo.Yqprice)
		inviteLevelDec, levelErr := decimal.NewFromString(addpriceVal)
		inviterLevelDec, inviterLevelErr := decimal.NewFromString(strings.TrimSpace(inviteInfo.Addprice))
		if levelErr != nil {
			sendError(w, "邀请码等级配置错误", 400)
			return
		}
		if inviterLevelErr == nil && inviterLevelDec.GreaterThan(decimal.Zero) && inviteLevelDec.LessThan(inviterLevelDec) {
			sendError(w, "邀请注册等级不能高于邀请人当前等级", 400)
			return
		}
	}

	var exist int64
	err = db.Get(&exist, "SELECT uid FROM lc_study_user WHERE `user` = ? LIMIT 1", req.Username)
	if exist > 0 {
		sendError(w, "账号已存在", 400)
		return
	} else if err != sql.ErrNoRows {
		sendError(w, "查询账号失败", 500)
		return
	}

	if len(req.Password) < 6 {
		sendError(w, "密码长度不能少于6位", 400)
		return
	}
	hasUpper := false
	hasLower := false
	hasDigit := false
	hasSpecial := false
	for _, c := range req.Password {
		if c >= 'A' && c <= 'Z' {
			hasUpper = true
		} else if c >= 'a' && c <= 'z' {
			hasLower = true
		} else if c >= '0' && c <= '9' {
			hasDigit = true
		} else {
			hasSpecial = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit || !hasSpecial {
		sendError(w, "密码必须包含大小写字母、数字和特殊字符", 400)
		return
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcryptCost)
	if err != nil {
		sendError(w, "密码加密失败", 500)
		return
	}

	nowStr := time.Now().Format("2006-01-02 15:04:05")

	res, err := db.Exec("INSERT INTO lc_study_user (`uuid`, `user`, `pass`, `name`, `endtime`, `addprice`, `active`) VALUES (?, ?, ?, ?, ?, ?, 1)",
		inviteInfo.UID, CleanStr(req.Username), string(hashed), CleanStr(req.Nickname), nowStr, addpriceVal)
	if err != nil {
		sendError(w, "创建用户失败", 500)
		return
	}
	newID, _ := res.LastInsertId()
	_ = updateEndtime(newID)

	inviterMoneyDec := decimal.Zero
	var inviterMoney string
	if err := db.QueryRow("SELECT COALESCE(money,0) FROM lc_study_user WHERE uid = ?", inviteInfo.UID).Scan(&inviterMoney); err == nil {
		inviterMoneyDec, _ = decimal.NewFromString(inviterMoney)
	}
	_ = insertLog("邀请码注册用户", fmt.Sprintf("新用户 %s 账号：%s 通过邀请码注册成功", req.Nickname, req.Username), decimal.Zero, inviterMoneyDec, inviteInfo.UID)

	newUserMoneyDec := decimal.Zero
	var newUserMoney string
	if err := db.QueryRow("SELECT COALESCE(money,0) FROM lc_study_user WHERE uid = ?", newID).Scan(&newUserMoney); err == nil {
		newUserMoneyDec, _ = decimal.NewFromString(newUserMoney)
	}
	_ = insertLog("用户注册", fmt.Sprintf("被 UID %d 邀请注册", inviteInfo.UID), decimal.Zero, newUserMoneyDec, newID)

	if clientIP != "" {
		regIPCache.Set(clientIP, true, 24*time.Hour)
	}

	sendSuccess(w, nil, "注册成功")
}
