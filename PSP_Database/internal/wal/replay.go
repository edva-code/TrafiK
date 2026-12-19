package wal

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/edva-code/TrafiK/internal/util"
	"github.com/edva-code/TrafiK/internal/util/faultpoint"
)

// Result says what Replay found, counted in groups.
type Result struct {
	Replayed  int    // complete groups that were applied
	Skipped   int    // complete groups already in the database (LSN ≤ lastCheckpoint)
	Discarded int    // incomplete groups: the write never finished
	LastLSN   uint64 // number of the last complete group's commit (0 if none)
}

// Replay reads the log at path and calls apply for every page image of every
// complete group, in order. That repairs the database after a crash.
//
// It stops at the first entry that isn't right: cut short, a bad checksum,
// an unknown type, a wrong length, or a number that doesn't follow on from
// the one before. That's where the crash cut the log off; anything after
// it is junk. A missing log, or one too short to have a header, is simply
// empty.
func Replay(path string, pageSize uint32, lastCheckpoint uint64,
	apply func(id uint32, image []byte) error) (Result, error) {
	var res Result

	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	defer f.Close()
	r := bufio.NewReader(f)

	header := make([]byte, HeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return res, nil // crashed while creating the log: nothing in it
	}
	if err := checkHeader(header, pageSize); err != nil {
		return res, fmt.Errorf("%s: %w", path, err)
	}

	var group []Image // images of the group being read, waiting for its commit
	var prevLSN uint64
	first := true
	head := make([]byte, EntryHeadSize)

	for {
		if _, err := io.ReadFull(r, head); err != nil {
			break // end of the log, or a cut-off head
		}
		h := decodeHead(head)
		if !first && h.lsn != prevLSN+1 {
			break // left over from before the log was emptied
		}
		if want := wantLen(h.typ, pageSize); want == 0 || h.payloadLen != want {
			break
		}
		payload := make([]byte, h.payloadLen)
		if _, err := io.ReadFull(r, payload); err != nil {
			break
		}
		if util.WALEntryChecksum(head, payload) != h.checksum {
			break
		}
		first = false
		prevLSN = h.lsn

		if h.typ == TypeImage {
			group = append(group, Image{ID: h.pageID, Buf: payload})
			continue
		}

		// A commit: the group is complete if the count matches.
		if int(binary.LittleEndian.Uint32(payload)) != len(group) {
			res.Discarded++
			group = nil
			continue
		}
		if h.lsn <= lastCheckpoint {
			res.Skipped++ // already written to the database before the crash
		} else {
			for _, img := range group {
				if err := apply(img.ID, img.Buf); err != nil {
					return res, err
				}
			}
			res.Replayed++
			if res.Replayed == 1 {
				faultpoint.Hit("recovery.mid-replay")
			}
		}
		res.LastLSN = h.lsn
		group = nil
	}

	if len(group) > 0 {
		res.Discarded++ // images with no commit after them
	}
	return res, nil
}
