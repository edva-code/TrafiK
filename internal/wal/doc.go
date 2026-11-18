// Package wal is the write-ahead log: every change is saved to a separate
// log file first, so that after a crash the database can be repaired.
package wal
