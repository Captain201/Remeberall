package main

// A tiny wrapper around the system SQLite C library (libsqlite3).
// It exists so the project needs no third-party Go modules at all.
//
// Rules of use:
//   - There is ONE connection, guarded by a mutex (see DB below).
//   - Always go through DB.Do (reads) or DB.Tx (writes). Inside those callbacks
//     use the *Conn you are given; never call DB.Do/DB.Tx again (deadlock).
//   - Rows come back as maps (column name -> int64, float64, string or nil),
//     which keeps the calling code short and lets handlers JSON-encode rows directly.

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

// SQLITE_TRANSIENT is a macro cgo cannot see, so wrap the call.
static int bind_text(sqlite3_stmt *s, int i, const char *v, int n) {
	return sqlite3_bind_text(s, i, v, n, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

// Row is one result row: column name -> int64 | float64 | string | nil.
type Row map[string]any

func (r Row) Int(k string) int64 {
	switch v := r[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	}
	return 0
}

func (r Row) Str(k string) string {
	s, _ := r[k].(string)
	return s
}

func (r Row) Null(k string) bool { return r[k] == nil }

// Conn is a single SQLite connection. Not safe for concurrent use; use DB.
type Conn struct{ h *C.sqlite3 }

func openConn(path string) (*Conn, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var h *C.sqlite3
	flags := C.int(C.SQLITE_OPEN_READWRITE | C.SQLITE_OPEN_CREATE | C.SQLITE_OPEN_FULLMUTEX)
	if rc := C.sqlite3_open_v2(cpath, &h, flags, nil); rc != C.SQLITE_OK {
		err := fmt.Errorf("sqlite open: %s", C.GoString(C.sqlite3_errmsg(h)))
		C.sqlite3_close(h)
		return nil, err
	}
	C.sqlite3_busy_timeout(h, 5000)
	c := &Conn{h}
	return c, c.Script("PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA foreign_keys=OFF;")
}

func (c *Conn) err() error {
	return errors.New("sqlite: " + C.GoString(C.sqlite3_errmsg(c.h)))
}

// Script runs one or more statements with no parameters (schema, pragmas).
func (c *Conn) Script(sql string) error {
	cs := C.CString(sql)
	defer C.free(unsafe.Pointer(cs))
	var em *C.char
	if rc := C.sqlite3_exec(c.h, cs, nil, nil, &em); rc != C.SQLITE_OK {
		msg := C.GoString(em)
		C.sqlite3_free(unsafe.Pointer(em))
		return errors.New("sqlite: " + msg)
	}
	return nil
}

func (c *Conn) prepare(q string, args []any) (*C.sqlite3_stmt, error) {
	cq := C.CString(q)
	defer C.free(unsafe.Pointer(cq))
	var st *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(c.h, cq, -1, &st, nil); rc != C.SQLITE_OK {
		return nil, c.err()
	}
	for i, a := range args {
		idx := C.int(i + 1)
		var rc C.int
		switch v := a.(type) {
		case nil:
			rc = C.sqlite3_bind_null(st, idx)
		case int:
			rc = C.sqlite3_bind_int64(st, idx, C.sqlite3_int64(v))
		case int64:
			rc = C.sqlite3_bind_int64(st, idx, C.sqlite3_int64(v))
		case *int64:
			if v == nil {
				rc = C.sqlite3_bind_null(st, idx)
			} else {
				rc = C.sqlite3_bind_int64(st, idx, C.sqlite3_int64(*v))
			}
		case bool:
			n := 0
			if v {
				n = 1
			}
			rc = C.sqlite3_bind_int64(st, idx, C.sqlite3_int64(n))
		case float64:
			rc = C.sqlite3_bind_double(st, idx, C.double(v))
		case string:
			cs := C.CString(v)
			rc = C.bind_text(st, idx, cs, C.int(len(v)))
			C.free(unsafe.Pointer(cs))
		case *string:
			if v == nil {
				rc = C.sqlite3_bind_null(st, idx)
			} else {
				cs := C.CString(*v)
				rc = C.bind_text(st, idx, cs, C.int(len(*v)))
				C.free(unsafe.Pointer(cs))
			}
		default:
			C.sqlite3_finalize(st)
			return nil, fmt.Errorf("sqlite: unsupported argument type %T", a)
		}
		if rc != C.SQLITE_OK {
			C.sqlite3_finalize(st)
			return nil, c.err()
		}
	}
	return st, nil
}

// Exec runs a statement and returns the last inserted row id and rows changed.
func (c *Conn) Exec(q string, args ...any) (lastID, changes int64, err error) {
	st, err := c.prepare(q, args)
	if err != nil {
		return 0, 0, err
	}
	defer C.sqlite3_finalize(st)
	for {
		rc := C.sqlite3_step(st)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return 0, 0, c.err()
		}
	}
	return int64(C.sqlite3_last_insert_rowid(c.h)), int64(C.sqlite3_changes(c.h)), nil
}

// Query runs a SELECT and returns every row.
func (c *Conn) Query(q string, args ...any) ([]Row, error) {
	st, err := c.prepare(q, args)
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(st)
	n := int(C.sqlite3_column_count(st))
	names := make([]string, n)
	for i := range names {
		names[i] = C.GoString(C.sqlite3_column_name(st, C.int(i)))
	}
	out := []Row{}
	for {
		rc := C.sqlite3_step(st)
		if rc == C.SQLITE_DONE {
			return out, nil
		}
		if rc != C.SQLITE_ROW {
			return nil, c.err()
		}
		row := make(Row, n)
		for i := 0; i < n; i++ {
			ci := C.int(i)
			switch C.sqlite3_column_type(st, ci) {
			case C.SQLITE_INTEGER:
				row[names[i]] = int64(C.sqlite3_column_int64(st, ci))
			case C.SQLITE_FLOAT:
				row[names[i]] = float64(C.sqlite3_column_double(st, ci))
			case C.SQLITE_TEXT:
				p := C.sqlite3_column_text(st, ci)
				row[names[i]] = C.GoStringN((*C.char)(unsafe.Pointer(p)), C.sqlite3_column_bytes(st, ci))
			default:
				row[names[i]] = nil
			}
		}
		out = append(out, row)
	}
}

// One returns the first row of a query, or nil when there are none.
func (c *Conn) One(q string, args ...any) (Row, error) {
	rows, err := c.Query(q, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

// DB serialises all access to the single connection.
type DB struct {
	mu     sync.Mutex
	c      *Conn
	closed bool
}

// errClosed is returned by Do and Tx after Close (a background task finishing during shutdown).
var errClosed = errors.New("database is closed")

func OpenDB(path string) (*DB, error) {
	c, err := openConn(path)
	if err != nil {
		return nil, err
	}
	return &DB{c: c}, nil
}

// Do runs fn with exclusive access (use for reads and one-off statements).
func (d *DB) Do(fn func(c *Conn) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return errClosed
	}
	return fn(d.c)
}

// Tx runs fn inside a transaction; it commits if fn returns nil, else rolls back.
func (d *DB) Tx(fn func(c *Conn) error) (err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return errClosed
	}
	if err = d.c.Script("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			d.c.Script("ROLLBACK")
			panic(p)
		}
		if err != nil {
			d.c.Script("ROLLBACK")
		}
	}()
	if err = fn(d.c); err != nil {
		return err
	}
	return d.c.Script("COMMIT")
}

// Close checkpoints the WAL into the main file and closes the database (called on shutdown). It waits for any
// running Do/Tx to finish (the mutex), and later calls get errClosed instead of touching a closed handle.
func (d *DB) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	d.closed = true
	d.c.Script("PRAGMA wal_checkpoint(TRUNCATE)") // best effort: leave a self-contained basana.db behind
	if rc := C.sqlite3_close(d.c.h); rc != C.SQLITE_OK {
		C.sqlite3_close_v2(d.c.h) // statements still open: let SQLite close once they are finalised
	}
}
