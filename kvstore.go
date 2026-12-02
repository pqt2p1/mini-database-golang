package main

import "bytes"

// KV provides a persistent store for keys up to 16 bytes and values up to 32 bytes.
type KV struct {
	tree *BPTreeDisk
}

func NewKV(fileName string) *KV {
	return &KV{tree: NewBPTreeDisk(fileName)}
}

func (db *KV) Get(key []byte) ([]byte, bool, error) {
	entry, found, err := db.tree.Find(key)
	if err != nil || !found {
		return nil, found, err
	}
	return bytes.Clone(entry.value[maxValueSize-entry.valueLength:]), true, nil
}

type KVPair struct {
	Key, Value []byte
}

// GetRange returns all key-value pairs between start and end, inclusive, in tree order.
func (db *KV) GetRange(start, end []byte) ([]KVPair, error) {
	lower, err := NewKeyEntryFromBytes(start)
	if err != nil {
		return nil, err
	}
	upper, err := NewKeyEntryFromBytes(end)
	if err != nil {
		return nil, err
	}
	if lower.compare(upper) > 0 {
		return nil, nil
	}
	it, err := db.tree.seekGE(lower)
	if err != nil {
		return nil, err
	}
	defer it.Close()
	var pairs []KVPair
	for item, valid := it.Deref(); valid && item.key.compare(upper) <= 0; item, valid = it.Deref() {
		pairs = append(pairs, KVPair{
			Key:   bytes.Clone(item.key.data[maxKeySize-item.key.length:]),
			Value: bytes.Clone(item.value[maxValueSize-item.valueLength:]),
		})
		if err := it.Next(); err != nil {
			return nil, err
		}
	}
	return pairs, nil
}

func (db *KV) Set(key, value []byte) error {
	return db.tree.Set(key, value)
}

func (db *KV) Del(key []byte) (bool, error) {
	return db.tree.Del(key)
}
