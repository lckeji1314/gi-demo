package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

var jzMenuCreated bool

func ensureJuziEntries(ctx context.Context) error {
	return RunInTransactionCtx(ctx, func(tx *sqlx.Tx) error {
		var count int
		if err := tx.GetContext(ctx, &count, "SELECT COUNT(*) FROM lc_study_menu WHERE component=?", "campus-sports/juzi-sports/index"); err != nil {
			return err
		}
		if count == 0 {
			var sibling struct {
				ID       string `db:"id"`
				ParentID string `db:"parent_id"`
			}
			err := tx.GetContext(ctx, &sibling, "SELECT id,parent_id FROM lc_study_menu WHERE component IN ('campus-sports/pojie-sports/index','campus-sports/xingtu-sports/index','campus-sports/thunder-sports/index') ORDER BY id LIMIT 1")
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				id := GenerateOrderID()
				if _, err = tx.ExecContext(ctx, `INSERT INTO lc_study_menu(id,parent_id,path,component,redirect,type,title,svg_icon,icon,keep_alive,hidden,sort,active_menu,breadcrumb,status,permission,show_in_tabs,affix,always_show) VALUES(?,?,'/campus-sports/juzi-sports','campus-sports/juzi-sports/index','',2,'橘子运动','','IconThunderbolt',1,0,92,'',1,1,'',1,0,0)`, id, sibling.ParentID); err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO lc_study_menu_role(menu_id,`role`) SELECT ?,`role` FROM lc_study_menu_role WHERE menu_id=?", id, sibling.ID); err != nil {
					return err
				}
				jzMenuCreated = true
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO lc_study_sync_task(interface_id,task_key,is_enabled,cron_expression,config_json) SELECT 0,'juzi_sync',1,'0 */5 * * * *','{}' WHERE NOT EXISTS(SELECT 1 FROM lc_study_sync_task WHERE interface_id=0 AND task_key='juzi_sync')`)
		return err
	})
}
