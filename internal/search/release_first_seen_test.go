package search

// Older snapshots without FirstSeen run only the common probes.
func init() { releaseFirstSeenSQL = firstSeenSQL }
