package main

import (
	"errors"
	"os"
	"sort"
)

type iterFrame struct {
	offset uint64
	page   BTreeInternalPage
	child  int
}

// BIter walks the tree in key order. Close it when stopping before exhaustion.
// Close or exhaust it before making other calls on the same tree handle.
type BIter struct {
	tree       *BPTreeDisk
	reader     diskPagePath
	path       []iterFrame
	leafOffset uint64
	leaf       BTreeLeafPage
	pos        int
}

// SeekGE positions an iterator at the first record whose key is at least key.
func (tree *BPTreeDisk) SeekGE(key []byte) (*BIter, error) {
	lower, err := NewKeyEntryFromBytes(key)
	if err != nil {
		return nil, err
	}
	return tree.seekGE(lower)
}

func (tree *BPTreeDisk) seekGE(lower KeyEntry) (*BIter, error) {
	tree.mu.RLock()
	file, err := os.Open(tree.fileName)
	if err != nil {
		tree.mu.RUnlock()
		if errors.Is(err, os.ErrNotExist) {
			return &BIter{}, nil
		}
		return nil, err
	}
	it := &BIter{tree: tree, reader: diskPagePath{file: file, offsets: make(map[uint64]struct{})}}
	meta, _, err := loadDiskMeta(file)
	if err != nil {
		return nil, errors.Join(err, it.Close())
	}
	if meta.header.nextPage == 0 {
		return it, it.Close()
	}
	if err := it.descend(meta.header.nextPage, &lower); err != nil {
		return nil, errors.Join(err, it.Close())
	}
	if !it.Valid() {
		if err := it.nextLeaf(); err != nil {
			return nil, errors.Join(err, it.Close())
		}
	}
	return it, nil
}

func (it *BIter) descend(offset uint64, lower *KeyEntry) error {
	for {
		block, err := it.reader.read(offset)
		if err != nil {
			return err
		}
		if len(it.path) > 0 && block[0] == leafPageType {
			leaf, err := decodeLeafPage(block[:], offset)
			if err != nil {
				return err
			}
			it.leaf, it.leafOffset, it.pos = leaf, offset, 0
			if lower != nil {
				it.pos = sort.Search(int(leaf.nkv), func(i int) bool {
					return leaf.kv[i].key.compare(*lower) >= 0
				})
			}
			return nil
		}
		page, err := decodeInternalPage(block[:], offset)
		if err != nil {
			return err
		}
		child := 0
		if lower != nil {
			// Equal keys may span leaves, including the child before the first equal separator.
			firstGE := sort.Search(int(page.nkey), func(i int) bool {
				return page.keys[i].compare(*lower) >= 0
			})
			child = max(0, firstGE-1)
		}
		it.path = append(it.path, iterFrame{offset: offset, page: page, child: child})
		offset = page.children[child]
	}
}

func (it *BIter) Valid() bool {
	return it.leafOffset != 0 && it.pos < int(it.leaf.nkv)
}

func (it *BIter) Deref() (KeyVal, bool) {
	if !it.Valid() {
		return KeyVal{}, false
	}
	return it.leaf.kv[it.pos], true
}

func (it *BIter) Next() error {
	if !it.Valid() {
		return nil
	}
	it.pos++
	if it.Valid() {
		return nil
	}
	if err := it.nextLeaf(); err != nil {
		return errors.Join(err, it.Close())
	}
	return nil
}

func (it *BIter) nextLeaf() error {
	delete(it.reader.offsets, it.leafOffset)
	it.leafOffset = 0
	for len(it.path) != 0 {
		last := len(it.path) - 1
		frame := &it.path[last]
		frame.child++
		if frame.child < int(frame.page.nkey) {
			return it.descend(frame.page.children[frame.child], nil)
		}
		delete(it.reader.offsets, frame.offset)
		it.path = it.path[:last]
	}
	return it.Close()
}

func (it *BIter) Close() error {
	if it.reader.file == nil {
		return nil
	}
	err := it.reader.file.Close()
	it.reader = diskPagePath{}
	it.path = nil
	it.leafOffset = 0
	it.tree.mu.RUnlock()
	it.tree = nil
	return err
}
