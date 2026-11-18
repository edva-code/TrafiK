// Package index finds, adds and removes records by their primary key. It
// hashes the key to pick a bucket page, then looks through that page and
// any overflow pages linked to it.
package index
