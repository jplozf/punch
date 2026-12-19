package main

// SQLite databases. The driver is pure Go (SQLite compiled to WebAssembly and
// run by wazero), so punch still builds without a C compiler.

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"github.com/tetratelabs/wazero"
)

const maxDBRows = 100_000

// dbError marks errors that come from the database, so that they get E0010.
type dbError struct{ err error }

func (e dbError) Error() string { return e.err.Error() }
func (e dbError) Unwrap() error { return e.err }

func dbErr(err error) error {
	if err == nil {
		return nil
	}
	return dbError{err}
}

var errNoDatabase = dbError{errors.New("no database is open (use db-open)")}

// sqliteCacheDir overrides where compiled code is kept; tests set it.
var sqliteCacheDir string

var sqliteOnce sync.Once

// prepareSQLite makes the WebAssembly engine keep its compiled SQLite on disk:
// compiling takes about a second and a half, loading the copy a few milliseconds.
func prepareSQLite(stateDir string) {
	sqliteOnce.Do(func() {
		dir := sqliteCacheDir
		if dir == "" {
			dir = filepath.Join(stateDir, "cache")
		}
		cache, err := wazero.NewCompilationCacheWithDir(dir)
		if err != nil {
			cache = wazero.NewCompilationCache() // memory only
		}
		sqlite3.RuntimeConfig = wazero.NewRuntimeConfig().WithCompilationCache(cache)
	})
}

// OpenDB opens a database file, creating it if create is set.
func (vm *VM) OpenDB(path string, create bool) error {
	path = expandPath(path)
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return pathError("db-open", path, "is a directory")
	case err != nil && !create:
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	prepareSQLite(vm.StateDir)
	mode := "rw"
	if create {
		mode = "rwc"
	}
	slashed := filepath.ToSlash(abs)
	if slashed[0] != '/' { // a Windows drive letter
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed, RawQuery: "mode=" + mode}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return dbErr(err)
	}
	db.SetMaxOpenConns(1) // one connection: BEGIN ... COMMIT stays together
	// Opening is lazy; this fails now if the file is not a database.
	if _, err := db.Exec("SELECT count(*) FROM sqlite_master"); err != nil {
		db.Close()
		return dbErr(err)
	}
	vm.CloseDB()
	vm.db, vm.dbPath = db, abs
	return nil
}

// CloseDB closes the current database, if there is one.
func (vm *VM) CloseDB() error {
	if vm.db == nil {
		return nil
	}
	err := vm.db.Close()
	vm.db, vm.dbPath = nil, ""
	return dbErr(err)
}

// dbContext returns a context that Ctrl+C cancels.
func (vm *VM) dbContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if vm.interrupted.Load() {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() { close(done); cancel() }
}

// dbFailure turns a failed statement into an error, telling Ctrl+C apart.
func (vm *VM) dbFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil && vm.interrupted.Load() {
		return errInterrupted
	}
	return dbErr(err)
}

// bindArgs converts the values of a parameter array for the driver.
func bindArgs(params Value) ([]any, error) {
	args := make([]any, len(params.Items))
	for i, v := range params.Items {
		switch v.Kind {
		case KindNumber:
			if v.Integer {
				args[i] = v.Int
			} else if v.Num == math.Trunc(v.Num) && math.Abs(v.Num) < 1<<53 {
				args[i] = int64(v.Num) // whole numbers stay integers in the database
			} else {
				args[i] = v.Num
			}
		case KindString:
			args[i] = v.Str
		case KindBool:
			args[i] = map[bool]int64{false: 0, true: 1}[v.Bool]
		default:
			return nil, fmt.Errorf("cannot bind a %s to an SQL parameter", typeName(v))
		}
	}
	return args, nil
}

// fromDB converts a column value; ok is false for NULL, which punch cannot hold.
func fromDB(x any) (Value, bool) {
	switch x := x.(type) {
	case nil:
		return Value{}, false
	case int64:
		return Value{Kind: KindNumber, Num: float64(x)}, true
	case float64:
		return Value{Kind: KindNumber, Num: x}, true
	case string:
		return str(x), true
	case bool:
		return boolean(x), true
	case []byte:
		return str(hex.EncodeToString(x)), true
	case time.Time:
		return stamp(x), true
	}
	return str(fmt.Sprint(x)), true
}

// Query runs a statement that returns rows: an array with one dict per row.
func (vm *VM) Query(query string, args []any) (Value, error) {
	if vm.db == nil {
		return Value{}, errNoDatabase
	}
	ctx, done := vm.dbContext()
	defer done()
	rows, err := vm.db.QueryContext(ctx, query, args...)
	if err != nil {
		return Value{}, vm.dbFailure(ctx, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return Value{}, dbErr(err)
	}
	result := Value{Kind: KindArray, Items: []Value{}}
	cells := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range cells {
		ptrs[i] = &cells[i]
	}
	for rows.Next() {
		if len(result.Items) >= maxDBRows {
			return Value{}, dbErr(fmt.Errorf("the query returned more than %d rows (use LIMIT)", maxDBRows))
		}
		if err := rows.Scan(ptrs...); err != nil {
			return Value{}, dbErr(err)
		}
		row := make(map[string]Value, len(cols))
		for i, name := range cols {
			if v, ok := fromDB(cells[i]); ok {
				row[name] = v
			}
		}
		result.Items = append(result.Items, Value{Kind: KindDict, Entries: row})
	}
	if err := rows.Err(); err != nil {
		return Value{}, vm.dbFailure(ctx, err)
	}
	return result, nil
}

// Exec runs a statement that changes the database and returns the number of rows it affected.
func (vm *VM) Exec(query string, args []any) (int, error) {
	if vm.db == nil {
		return 0, errNoDatabase
	}
	ctx, done := vm.dbContext()
	defer done()
	res, err := vm.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, vm.dbFailure(ctx, err)
	}
	n, err := res.RowsAffected()
	return int(n), dbErr(err)
}

// popSQL takes `"sql"` or `"sql" [ params ]` off the stack.
func (vm *VM) popSQL(word string) (string, []any, error) {
	top, err := vm.Pop()
	if err != nil {
		return "", nil, err
	}
	var args []any
	if top.Kind == KindArray {
		if args, err = bindArgs(top); err != nil {
			return "", nil, err
		}
		if top, err = vm.Pop(); err != nil {
			return "", nil, err
		}
	}
	if top.Kind != KindString {
		return "", nil, fmt.Errorf(`%s expects "sql" or "sql" [ parameters ]`, word)
	}
	return top.Str, args, nil
}

func init() {
	for name, doc := range map[string]wordDoc{
		"db-open":  {"Database", `( "file" -- )`, "Open an existing SQLite database"},
		"db-new":   {"Database", `( "file" -- )`, "Open a SQLite database, creating it if needed"},
		"db-close": {"Database", "( -- )", "Close the current database"},
		"db-path":  {"Database", "( -- s )", `Path of the open database, or "" if none`},
		"db-query": {"Database", `( "sql" [params] -- rows )`, "Run a SELECT: an array with one dict per row (NULL columns are left out)"},
		"db-exec":  {"Database", `( "sql" [params] -- n )`, "Run INSERT, UPDATE, CREATE...: the number of rows changed"},
	} {
		builtinDocs[name] = doc
	}
}
