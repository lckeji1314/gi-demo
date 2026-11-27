package main

import (
	"context"
	"log"

	"github.com/jmoiron/sqlx"
)

// RunInTransactionCtx wraps sqlx transactions and logs failures at the boundary.
func RunInTransactionCtx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		log.Printf("[DB ERROR] op=BeginTxx caller=%s err=%v", diagnosticCaller(2), err)
		return err
	}

	defer func() {
		if p := recover(); p != nil {
			if err := tx.Rollback(); err != nil {
				log.Printf("[DB ERROR] op=RollbackAfterPanic caller=%s err=%v", diagnosticCaller(2), err)
			}
			panic(p)
		}
	}()

	if err := fn(tx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			log.Printf("[DB ERROR] op=Rollback caller=%s err=%v original_err=%v", diagnosticCaller(2), rollbackErr, err)
		}
		log.Printf("[TRANSACTION ERROR] caller=%s err=%v", diagnosticCaller(2), err)
		return err
	}

	if err := tx.Commit(); err != nil {
		log.Printf("[DB ERROR] op=Commit caller=%s err=%v", diagnosticCaller(2), err)
		return err
	}
	return nil
}