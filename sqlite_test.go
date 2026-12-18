package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain keeps the compiled SQLite for the whole run, as punch does between runs.
func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "punch-wasm-")
	sqliteCacheDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// dbVM returns a VM with a fresh database open.
func dbVM(t *testing.T) *VM {
	t.Helper()
	vm := newTestVM(t)
	path := filepath.Join(t.TempDir(), "test.db")
	if err := vm.Run(`"` + path + `" db-new`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { vm.CloseDB() })
	return vm
}

func TestDatabaseRoundTrip(t *testing.T) {
	vm := dbVM(t)
	run := func(code string) {
		t.Helper()
		if err := vm.Run(code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	run(`"CREATE TABLE p (id INTEGER PRIMARY KEY, name TEXT, lat REAL, note TEXT, ok BOOLEAN, seen DATETIME, raw BLOB)" db-exec`)
	if vm.Stack[0].Num != 0 {
		t.Fatalf("CREATE changed %v rows", vm.Stack[0].Num)
	}
	run(`clear "INSERT INTO p (name, lat, ok, seen, raw) VALUES (?, ?, ?, '2026-12-14 19:02:34', x'00ff'), (?, ?, ?, NULL, NULL)"
	     [ "Paris" 48.8566 true "Rome" 41.9 false ] db-exec`)
	if vm.Stack[0].Num != 2 {
		t.Fatalf("inserted %v rows, want 2", vm.Stack[0].Num)
	}
	run(`clear "SELECT * FROM p ORDER BY id" db-query >json`)
	want := `[{"id":1,"lat":48.8566,"name":"Paris","ok":1,"raw":"00ff","seen":1797274954},{"id":2,"lat":41.9,"name":"Rome","ok":0}]`
	if got := vm.Stack[0].Str; got != want {
		t.Errorf("rows:\n got %s\nwant %s", got, want)
	}
	// NULL columns are simply absent, and parameters are matched by value.
	run(`clear "SELECT name FROM p WHERE name = ? AND note IS NULL" [ "Rome" ] db-query 0 get "note" has`)
	if inline(vm) != "stack: [ false ]" {
		t.Error(inline(vm))
	}
	run(`clear "SELECT count(*) AS n FROM p" db-query 0 get "n" dget`)
	if inline(vm) != "stack: [ 2 ]" {
		t.Error(inline(vm))
	}
	// Whole numbers are bound as integers, so they match INTEGER columns and print without decimals.
	run(`clear "SELECT name FROM p WHERE id = ?" [ 2 ] db-query 0 get "name" dget`)
	if inline(vm) != `stack: [ "Rome" ]` {
		t.Error(inline(vm))
	}
	run(`clear "SELECT name FROM p WHERE id = 99" db-query len`)
	if inline(vm) != "stack: [ 0 ]" {
		t.Error(inline(vm))
	}
	// The seen column is a punch time.
	run(`clear "SELECT seen FROM p WHERE id = 1" db-query 0 get "seen" dget datetime`)
	if inline(vm) != `stack: [ "2026-12-14 19:02:34" ]` && time.Local.String() == "UTC" {
		t.Error(inline(vm))
	}

	// Transactions work because there is a single connection.
	run(`clear "BEGIN" db-exec "DELETE FROM p" db-exec "ROLLBACK" db-exec clear "SELECT count(*) AS n FROM p" db-query 0 get "n" dget`)
	if inline(vm) != "stack: [ 2 ]" {
		t.Errorf("ROLLBACK did not restore the rows: %s", inline(vm))
	}
}

func TestDatabaseOpenClose(t *testing.T) {
	vm := newTestVM(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "a.db")
	for in, code := range map[string]int{
		`"` + path + `" db-open`:        7,  // missing file: db-open never creates one
		`"SELECT 1" db-query`:           10, // nothing open
		`db-close`:                      10,
		`1 db-open`:                     3,
		`"SELECT 1" [ { 1 } ] db-query`: 3, // a block cannot be a parameter
		`"SELECT 1" [ 1 ] 5 db-query`:   3,
		`"` + dir + `" db-open`:         7, // a directory, not a database
	} {
		if err := vm.Run(in); err == nil || errorCode(err) != code {
			t.Errorf("%s: got %v (E%04d), want E%04d", in, err, errorCode(err), code)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("db-open created a file")
	}

	notDB := filepath.Join(dir, "notes.txt")
	os.WriteFile(notDB, []byte("this is not a database, just a text file that is long enough to try"), 0o644)
	if err := vm.Run(`"` + notDB + `" db-open`); err == nil || errorCode(err) != 10 {
		t.Errorf("a text file: %v", err)
	}

	if err := vm.Run(`db-path "` + path + `" db-new db-path "CREATE TABLE t (x)" db-exec "INSERT INTO t VALUES (1)" db-exec db-close db-path "` + path + `" db-open "SELECT x FROM t" db-query len`); err != nil {
		t.Fatal(err)
	}
	if got, want := inline(vm), `stack: [ "" "`+path+`" 0 1 "" 1 ]`; got != want {
		t.Errorf("db-path / reopen:\n got %s\nwant %s", got, want)
	}
	vm.CloseDB()

	// The data survived a close and an open, and a bad statement is E0010.
	if err := vm.Run(`clear "` + path + `" db-open "SELEC 1" db-query`); err == nil || errorCode(err) != 10 {
		t.Errorf("bad SQL: %v", err)
	}
	if err := vm.Run(`"SELECT ? + ?" [ 1 ] db-query`); err == nil || errorCode(err) != 10 {
		t.Errorf("missing parameter: %v", err)
	}
	vm.CloseDB()
}

func TestDatabaseLimitsAndInterrupt(t *testing.T) {
	vm := dbVM(t)
	err := vm.Run(`"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 100001) SELECT x FROM c" db-query`)
	if err == nil || !strings.Contains(err.Error(), "LIMIT") || errorCode(err) != 10 {
		t.Errorf("row limit: %v", err)
	}

	// Ctrl+C stops a query that never ends.
	go func() {
		time.Sleep(300 * time.Millisecond)
		vm.interrupted.Store(true)
	}()
	start := time.Now()
	err = vm.Run(`"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c) SELECT count(*) FROM c" db-query`)
	if err != errInterrupted || time.Since(start) > 3*time.Second {
		t.Errorf("interrupt: %v after %v", err, time.Since(start))
	}
	vm.interrupted.Store(false)
	if err := vm.Run(`clear "SELECT 1 AS one" db-query len`); err != nil {
		t.Errorf("the database should still work after an interrupt: %v", err)
	}
}

func TestFail(t *testing.T) {
	err := newTestVM(t).Run(`"Unknown place: Atlantis" fail`)
	if err == nil || err.Error() != "Unknown place: Atlantis" {
		t.Errorf("fail: %v", err)
	}
	if newTestVM(t).Run(`1 fail`) == nil {
		t.Error("fail needs a string")
	}
}

// The places library, with the sample database, feeding the astro library.
func TestPlacesLibrary(t *testing.T) {
	vm := newTestVM(t)
	for _, lib := range []string{"astro.rpn", "places.rpn"} {
		if err := vm.EvalFile(lib); err != nil {
			t.Fatal(lib, err)
		}
	}
	sample := t.TempDir() + "/places.db"
	data, err := os.ReadFile("places.db")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(sample, data, 0o644)
	run := func(code string) {
		t.Helper()
		if err := vm.Run(code); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	run(`"` + sample + `" db-open "pARIS" place`) // case does not matter
	if inline(vm) != "stack: [ 48.8566 2.3522 ]" {
		t.Error(inline(vm))
	}
	run(`clear places len "%observatory" place-find len`)
	if inline(vm) != "stack: [ 50 3 ]" {
		t.Errorf("sample database: %s", inline(vm))
	}

	// Feeding astro: the Sun rises and sets in Paris at sensible times, and not at all in Tromsø in December.
	run(`clear "2026-12-14 12:00" >date "Paris" place sunrise "2026-12-14 12:00" >date "Paris" place sunset - -3600 / `)
	if hours := vm.Stack[0].Num; hours < 8 || hours > 8.5 {
		t.Errorf("day length in Paris: %v h", hours)
	}
	if err := vm.Run(`"2026-12-14" >date "Tromsø" place sunrise`); err == nil {
		t.Error("the Sun does not rise in Tromsø in mid-December")
	}

	// Adding, replacing, listing and deleting.
	run(`clear "Test Site" 10 20 place-add "test site" 11 21 place-add "TEST SITE" place`)
	if inline(vm) != "stack: [ 11 21 ]" {
		t.Errorf("replace: %s", inline(vm))
	}
	run(`clear "Test Site" place-del "%test%" place-find len`)
	if inline(vm) != "stack: [ 0 ]" {
		t.Error(inline(vm))
	}
	for in, msg := range map[string]string{
		`"Atlantis" place`:         "Unknown place: Atlantis",
		`"Atlantis" place-del`:     "No such place",
		`"Nowhere" 91 0 place-add`: "CHECK",
	} {
		if err := vm.Run(in); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: got %v, want %q", in, err, msg)
		}
	}
}
