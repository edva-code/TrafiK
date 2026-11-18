// Package engine ties the database together. It opens and closes it, and
// lets many reads run at once but only one write at a time.
package engine
