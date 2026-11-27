package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"regexp"
	"strings"

	"github.com/jmoiron/sqlx"
)

const maxLoggedSQLLength = 600

type requestLogContextKey struct{}

type requestLogContext struct {
	Method string
	Path   string
	Remote string
}

type loggedDB struct {
	*sqlx.DB
}

type loggedSQLRow struct {
	row     *sql.Row
	op      string
	query   string
	request string
}

type loggedSQLXRow struct {
	row     *sqlx.Row
	op      string
	query   string
	request string
}

func (d *loggedDB) Get(dest interface{}, query string, args ...interface{}) error {
	err := d.DB.Get(dest, query, args...)
	logDatabaseError("Get", query, err)
	return err
}

func (d *loggedDB) GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error {
	err := d.DB.GetContext(ctx, dest, query, args...)
	logDatabaseErrorWithRequest("GetContext", query, err, requestLogContextFromContext(ctx))
	return err
}

func (d *loggedDB) Select(dest interface{}, query string, args ...interface{}) error {
	err := d.DB.Select(dest, query, args...)
	logDatabaseError("Select", query, err)
	return err
}

func (d *loggedDB) SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error {
	err := d.DB.SelectContext(ctx, dest, query, args...)
	logDatabaseErrorWithRequest("SelectContext", query, err, requestLogContextFromContext(ctx))
	return err
}

func (d *loggedDB) Exec(query string, args ...interface{}) (sql.Result, error) {
	res, err := d.DB.Exec(query, args...)
	logDatabaseError("Exec", query, err)
	return res, err
}

func (d *loggedDB) ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error) {
	res, err := d.DB.ExecContext(ctx, query, args...)
	logDatabaseErrorWithRequest("ExecContext", query, err, requestLogContextFromContext(ctx))
	return res, err
}

func (d *loggedDB) NamedExec(query string, arg interface{}) (sql.Result, error) {
	res, err := d.DB.NamedExec(query, arg)
	logDatabaseError("NamedExec", query, err)
	return res, err
}

func (d *loggedDB) NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error) {
	res, err := d.DB.NamedExecContext(ctx, query, arg)
	logDatabaseErrorWithRequest("NamedExecContext", query, err, requestLogContextFromContext(ctx))
	return res, err
}

func (d *loggedDB) Query(query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := d.DB.Query(query, args...)
	logDatabaseError("Query", query, err)
	return rows, err
}

func (d *loggedDB) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := d.DB.QueryContext(ctx, query, args...)
	logDatabaseErrorWithRequest("QueryContext", query, err, requestLogContextFromContext(ctx))
	return rows, err
}

func (d *loggedDB) Queryx(query string, args ...interface{}) (*sqlx.Rows, error) {
	rows, err := d.DB.Queryx(query, args...)
	logDatabaseError("Queryx", query, err)
	return rows, err
}

func (d *loggedDB) QueryxContext(ctx context.Context, query string, args ...interface{}) (*sqlx.Rows, error) {
	rows, err := d.DB.QueryxContext(ctx, query, args...)
	logDatabaseErrorWithRequest("QueryxContext", query, err, requestLogContextFromContext(ctx))
	return rows, err
}

func (d *loggedDB) NamedQuery(query string, arg interface{}) (*sqlx.Rows, error) {
	rows, err := d.DB.NamedQuery(query, arg)
	logDatabaseError("NamedQuery", query, err)
	return rows, err
}

func (d *loggedDB) NamedQueryContext(ctx context.Context, query string, arg interface{}) (*sqlx.Rows, error) {
	rows, err := d.DB.NamedQueryContext(ctx, query, arg)
	logDatabaseErrorWithRequest("NamedQueryContext", query, err, requestLogContextFromContext(ctx))
	return rows, err
}

func (d *loggedDB) QueryRow(query string, args ...interface{}) *loggedSQLRow {
	return &loggedSQLRow{
		row:   d.DB.QueryRow(query, args...),
		op:    "QueryRow",
		query: query,
	}
}

func (d *loggedDB) QueryRowContext(ctx context.Context, query string, args ...interface{}) *loggedSQLRow {
	return &loggedSQLRow{
		row:     d.DB.QueryRowContext(ctx, query, args...),
		op:      "QueryRowContext",
		query:   query,
		request: requestLogContextFromContext(ctx),
	}
}

func (d *loggedDB) QueryRowx(query string, args ...interface{}) *loggedSQLXRow {
	return &loggedSQLXRow{
		row:   d.DB.QueryRowx(query, args...),
		op:    "QueryRowx",
		query: query,
	}
}

func (d *loggedDB) QueryRowxContext(ctx context.Context, query string, args ...interface{}) *loggedSQLXRow {
	return &loggedSQLXRow{
		row:     d.DB.QueryRowxContext(ctx, query, args...),
		op:      "QueryRowxContext",
		query:   query,
		request: requestLogContextFromContext(ctx),
	}
}

func (d *loggedDB) Begin() (*sql.Tx, error) {
	tx, err := d.DB.Begin()
	logDatabaseError("Begin", "", err)
	return tx, err
}

func (d *loggedDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	tx, err := d.DB.BeginTx(ctx, opts)
	logDatabaseErrorWithRequest("BeginTx", "", err, requestLogContextFromContext(ctx))
	return tx, err
}

func (d *loggedDB) Beginx() (*sqlx.Tx, error) {
	tx, err := d.DB.Beginx()
	logDatabaseError("Beginx", "", err)
	return tx, err
}

func (d *loggedDB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, error) {
	tx, err := d.DB.BeginTxx(ctx, opts)
	logDatabaseErrorWithRequest("BeginTxx", "", err, requestLogContextFromContext(ctx))
	return tx, err
}

func (d *loggedDB) Prepare(query string) (*sql.Stmt, error) {
	stmt, err := d.DB.Prepare(query)
	logDatabaseError("Prepare", query, err)
	return stmt, err
}

func (d *loggedDB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	stmt, err := d.DB.PrepareContext(ctx, query)
	logDatabaseErrorWithRequest("PrepareContext", query, err, requestLogContextFromContext(ctx))
	return stmt, err
}

func (d *loggedDB) Preparex(query string) (*sqlx.Stmt, error) {
	stmt, err := d.DB.Preparex(query)
	logDatabaseError("Preparex", query, err)
	return stmt, err
}

func (d *loggedDB) PreparexContext(ctx context.Context, query string) (*sqlx.Stmt, error) {
	stmt, err := d.DB.PreparexContext(ctx, query)
	logDatabaseErrorWithRequest("PreparexContext", query, err, requestLogContextFromContext(ctx))
	return stmt, err
}

func (d *loggedDB) PrepareNamed(query string) (*sqlx.NamedStmt, error) {
	stmt, err := d.DB.PrepareNamed(query)
	logDatabaseError("PrepareNamed", query, err)
	return stmt, err
}

func (d *loggedDB) PrepareNamedContext(ctx context.Context, query string) (*sqlx.NamedStmt, error) {
	stmt, err := d.DB.PrepareNamedContext(ctx, query)
	logDatabaseErrorWithRequest("PrepareNamedContext", query, err, requestLogContextFromContext(ctx))
	return stmt, err
}

func (r *loggedSQLRow) Scan(dest ...interface{}) error {
	err := r.row.Scan(dest...)
	logDatabaseErrorWithRequest(r.op+".Scan", r.query, err, r.request)
	return err
}

func (r *loggedSQLXRow) Scan(dest ...interface{}) error {
	err := r.row.Scan(dest...)
	logDatabaseErrorWithRequest(r.op+".Scan", r.query, err, r.request)
	return err
}

func (r *loggedSQLXRow) StructScan(dest interface{}) error {
	err := r.row.StructScan(dest)
	logDatabaseErrorWithRequest(r.op+".StructScan", r.query, err, r.request)
	return err
}

func (r *loggedSQLXRow) SliceScan() ([]interface{}, error) {
	values, err := r.row.SliceScan()
	logDatabaseErrorWithRequest(r.op+".SliceScan", r.query, err, r.request)
	return values, err
}

func (r *loggedSQLXRow) MapScan(dest map[string]interface{}) error {
	err := r.row.MapScan(dest)
	logDatabaseErrorWithRequest(r.op+".MapScan", r.query, err, r.request)
	return err
}

func logDatabaseError(op, query string, err error) {
	logDatabaseErrorWithRequest(op, query, err, "")
}

func logDatabaseErrorWithRequest(op, query string, err error, request string) {
	if !shouldLogDatabaseError(err) {
		return
	}
	if request != "" {
		log.Printf("[DB ERROR] op=%s caller=%s request=%q query=%q err=%v", op, diagnosticCaller(3), request, compactSQL(query), err)
		return
	}
	log.Printf("[DB ERROR] op=%s caller=%s query=%q err=%v", op, diagnosticCaller(3), compactSQL(query), err)
}

func shouldLogDatabaseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

func requestLogContextFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	info, ok := ctx.Value(requestLogContextKey{}).(requestLogContext)
	if !ok {
		return ""
	}
	return info.Method + " " + info.Path + " remote=" + info.Remote
}

var sqlWhitespacePattern = regexp.MustCompile(`\s+`)

func compactSQL(query string) string {
	query = strings.TrimSpace(sqlWhitespacePattern.ReplaceAllString(query, " "))
	if len(query) <= maxLoggedSQLLength {
		return query
	}
	return query[:maxLoggedSQLLength] + "..."
}
