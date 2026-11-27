package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

var xtMenuCreated bool

func ensureXingtuEntries(ctx context.Context) error {
	// 沿用现有校园运动目录和该目录下订单页的角色范围。
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var exists int
		if err := tx.GetContext(ctx, &exists, "SELECT COUNT(*) FROM lc_study_menu WHERE component=?", "campus-sports/xingtu-sports/index"); err != nil {
			return err
		}
		if exists == 0 {
			var sibling struct {
				ID       string `db:"id"`
				ParentID string `db:"parent_id"`
			}
			err := tx.GetContext(ctx, &sibling, "SELECT id,parent_id FROM lc_study_menu WHERE component IN ('campus-sports/killer-sports/index','campus-sports/whale-sports/index','campus-sports/thunder-sports/index') ORDER BY id LIMIT 1")
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				id := GenerateOrderID()
				_, err = tx.ExecContext(ctx, `INSERT INTO lc_study_menu(id,parent_id,path,component,redirect,type,title,svg_icon,icon,keep_alive,hidden,sort,active_menu,breadcrumb,status,permission,show_in_tabs,affix,always_show) VALUES(?,?,'/campus-sports/xingtu-sports','campus-sports/xingtu-sports/index','',2,'星途运动','','IconThunderbolt',1,0,90,'',1,1,'',1,0,0)`, id, sibling.ParentID)
				if err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO lc_study_menu_role(menu_id,`role`) SELECT ?,`role` FROM lc_study_menu_role WHERE menu_id=?", id, sibling.ID); err != nil {
					return err
				}
				xtMenuCreated = true
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_sync_task(interface_id,task_key,is_enabled,cron_expression,config_json) SELECT 0,'xingtu_sync',1,'0 */10 * * * *','{}' WHERE NOT EXISTS(SELECT 1 FROM lc_study_sync_task WHERE interface_id=0 AND task_key='xingtu_sync')`)
		return err
	})
}
