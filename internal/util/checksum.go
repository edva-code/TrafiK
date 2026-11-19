package util

import "hash/crc32"

// A checksum is a small number worked out from a block of bytes. If any byte
// changes, the number changes too, so we can tell when data got damaged.

var zeros [4]byte

// PageChecksum works out the checksum of a page. The page keeps its own
// checksum in bytes 17-20, and those bytes can't be part of the sum, so we
// pretend they are zero. We don't actually write zeros into the page, because
// someone else might be reading it right now. Instead we add up the page in
// three parts: the bytes before 17, four zeros, then the bytes after 20.
func PageChecksum(page []byte) uint32 {
	crc := crc32.ChecksumIEEE(page[:17])
	crc = crc32.Update(crc, crc32.IEEETable, zeros[:])   // keep going with four zeros
	return crc32.Update(crc, crc32.IEEETable, page[21:]) // and the rest of the page
}

// HeaderChecksum works out the checksum of the file header at the start of
// page 0. The header is bytes 0-34; its checksum is stored right after it.
func HeaderChecksum(page0 []byte) uint32 {
	return crc32.ChecksumIEEE(page0[:35])
}

// WALEntryChecksum works out the checksum of one entry in the log file. An
// entry starts with a small header whose last 4 bytes hold the checksum, so we
// add up the 17 header bytes before that, then the entry's data.
func WALEntryChecksum(head, payload []byte) uint32 {
	crc := crc32.ChecksumIEEE(head[:17])
	return crc32.Update(crc, crc32.IEEETable, payload)
}
