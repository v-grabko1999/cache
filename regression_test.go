package cache

import (
	"bytes"
	"errors"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

type failingDeleteDriver struct {
	value          []byte
	getErr, delErr error
	gets, dels     int
}

func (d *failingDeleteDriver) Get([]byte) ([]byte, bool, error) {
	d.gets++
	return d.value, d.value != nil, d.getErr
}
func (*failingDeleteDriver) Set([]byte, []byte, int) error { return nil }
func (d *failingDeleteDriver) Del([]byte) error            { d.dels++; return d.delErr }
func (*failingDeleteDriver) CompareAndSwap([]byte, []byte, []byte, int) (bool, error) {
	return false, nil
}
func (*failingDeleteDriver) Clear() error { return nil }
func (*failingDeleteDriver) Close() error { return nil }

func TestGetAndDelReportsDeleteFailure(t *testing.T) {
	failure := errors.New("delete failed")
	d := &failingDeleteDriver{value: []byte("value"), delErr: failure}
	value, exists, err := NewCache(d).GetAndDel([]byte("key"))
	if !errors.Is(err, failure) || !exists || string(value) != "value" || d.dels != 1 {
		t.Fatalf("value=%q exists=%v err=%v deletes=%d", value, exists, err, d.dels)
	}
}

func TestGetAndDelDoesNotDeleteOnMissOrReadError(t *testing.T) {
	failure := errors.New("read failed")
	for _, d := range []*failingDeleteDriver{{}, {value: []byte("x"), getErr: failure}} {
		_, _, err := NewCache(d).GetAndDel([]byte("key"))
		if err != d.getErr || d.dels != 0 {
			t.Fatalf("err=%v deletes=%d", err, d.dels)
		}
	}
}

func TestUpdatePreviousChunkEncoding(t *testing.T) {
	// v0.3.0 encoded a map with two fields and kept a second version key.
	old := struct {
		Version uint64
		Data    map[string][]byte
	}{7, map[string][]byte{"key": []byte("old")}}
	raw, err := msgpack.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	d := &previousChunk{raw: raw}
	c := NewCache(d)
	ch, err := c.Chunk("previous", 0)
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := ch.GetRaw([]byte("key")); !ok || string(value) != "old" {
		t.Fatalf("previous value = %q, %t", value, ok)
	}
	ch.SetRaw([]byte("key"), []byte("new"))
	if err := ch.SaveChanges(); err != nil {
		t.Fatal(err)
	}
	var got ChunkRaw
	if err := msgpack.Unmarshal(d.raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != 8 || string(got.Data["key"]) != "new" {
		t.Fatalf("updated chunk: %+v", got)
	}
}

type previousChunk struct {
	CacheDriver
	raw []byte
}

func (d *previousChunk) Get(key []byte) ([]byte, bool, error) {
	return bytes.Clone(d.raw), true, nil
}

func (d *previousChunk) CompareAndSwap(key, expected, value []byte, ttl int) (bool, error) {
	if !bytes.Equal(expected, d.raw) {
		return false, nil
	}
	d.raw = bytes.Clone(value)
	return true, nil
}
