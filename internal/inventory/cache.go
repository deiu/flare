package inventory

// Input is one thing a scanner read (a lock file, a Docker image, a runtime
// folder), the fingerprint of what it read and the components it gave. The
// engine stores Inputs, so the next scan can skip an input whose fingerprint
// has not changed.
type Input struct {
	Path        string
	Kind        string
	Fingerprint string
	Components  []Component
}

// Cache answers whether an input is unchanged since the last scan. It returns
// the components stored for that path and fingerprint. A nil Cache given to a
// scanner means no cache: every input is read again.
type Cache interface {
	Get(path, fingerprint string) ([]Component, bool)
}
