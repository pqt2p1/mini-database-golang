package main

import (
	"bytes"
	"encoding/binary"
	"path/filepath"
	"testing"
)

func TestKVRangeIncludesDuplicatesAcrossLeaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "range.db")
	db := NewKV(path)
	key := func(n int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(n)) }
	checkEmpty := func(start, end int64) {
		t.Helper()
		if got, err := db.GetRange(key(start), key(end)); err != nil || len(got) != 0 {
			t.Fatalf("range [%d, %d] = %v, %v, want empty", start, end, got, err)
		}
	}
	checkEmpty(-1, 1)
	if err := db.tree.Insert(-2, 0); err != nil {
		t.Fatal(err)
	}
	count := int64(leafMaxKV + 5)
	for i := range count {
		if err := db.tree.Insert(-1, i); err != nil {
			t.Fatal(err)
		}
	}
	checkEmpty(0, 10)
	checkEmpty(-1, -2)
	got, err := db.GetRange(key(-1), key(-1))
	if err != nil || int64(len(got)) != count {
		t.Fatalf("got %d duplicate entries, %v, want %d", len(got), err, count)
	}
	for i, item := range got {
		if !bytes.Equal(item.Key, key(-1)) || !bytes.Equal(item.Value, key(int64(i))) {
			t.Fatalf("duplicate %d = %+v", i, item)
		}
	}
	it, err := db.tree.SeekGE(key(-10))
	if err != nil {
		t.Fatal(err)
	}
	if item, ok := it.Deref(); !ok || item != NewKeyValFromInt(-2, 0) {
		t.Errorf("seek before first key = %+v, %t", item, ok)
	}
	if err := it.Close(); err != nil || it.Valid() {
		t.Fatalf("close = %v, valid = %t", err, it.Valid())
	}
	if err := db.Set(key(0), nil); err != nil {
		t.Fatal(err)
	}
}

func TestSchemaRangeQueryReturnsCompleteRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.db")
	db := NewDB(path)
	def := TableDef{Cols: []string{"grp", "id", "score"}, Types: []uint8{TypeBytes, TypeInt64, TypeInt64}, PKeys: 2}
	for _, name := range []string{"scores", "other"} {
		def.Name = name
		if err := db.CreateTable(def); err != nil {
			t.Fatal(err)
		}
	}
	group := []byte{'a', 0, 255}
	for id := int64(60); id >= -60; id-- {
		row := (&Record{}).AddInt64("id", id).AddStr("grp", group).AddInt64("score", 3*id)
		if err := db.Upsert("scores", *row); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Upsert("other", *(&Record{}).AddStr("grp", group).AddInt64("id", 0).AddInt64("score", 99)); err != nil {
		t.Fatal(err)
	}
	db = NewDB(path)
	bounds := RangeRecord{
		Cols:      []string{"id", "grp"},
		ValStarts: []Value{{Type: TypeInt64, I64: -25}, {Type: TypeBytes, Str: group}},
		ValEnds:   []Value{{Type: TypeInt64, I64: 40}, {Type: TypeBytes, Str: group}},
	}
	rows, err := db.RangeQuery("scores", &bounds)
	if err != nil || len(rows) != 66 {
		t.Fatalf("range query returned %d rows, %v, want 66", len(rows), err)
	}
	for i, row := range rows {
		id := int64(i - 25)
		if len(row.Vals) != 3 || !bytes.Equal(row.Vals[0].Str, group) || row.Vals[1].I64 != id || row.Vals[2].I64 != 3*id {
			t.Fatalf("row %d = %+v", i, row)
		}
	}
	bounds.ValStarts[0].I64 = 100
	if rows, err := db.RangeQuery("scores", &bounds); err != nil || len(rows) != 0 {
		t.Fatalf("reversed bounds returned %d rows, %v", len(rows), err)
	}
}
