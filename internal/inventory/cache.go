package inventory

// Input is one thing a scanner read (a lock file, a Docker image, a runtime
// folder), the fingerprint of what it read, the components it gave and the
// entries it could not check. The
// engine stores Inputs, so the next scan can skip an input whose fingerprint
// has not changed.
type Input struct {
	Path        string
	Kind        string
	Fingerprint string
	Components  []Component
	NotChecked  []NotChecked
}

// Cache answers whether an input is unchanged since the last scan. It returns
// the whole stored Input for that path and fingerprint, so that a cache hit
// brings back the not-checked entries too. A nil Cache given to a
// scanner means no cache: every input is read again.
type Cache interface {
	Get(path, fingerprint string) (Input, bool)
}
