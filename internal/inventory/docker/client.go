// Package docker reads the Docker images and running containers on the Mac,
// and the base images that Dockerfiles in the selected folders name. It talks
// to the Docker Engine API over the local Unix socket only, and only when
// Docker already runs: it never starts Docker Desktop, never pulls an image
// and never runs the docker command (main design 11.1, engine design 5.4).
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// ErrNotRunning says that no Docker socket answered. The engine then skips
// the image scan; it is not an error for the person.
var ErrNotRunning = errors.New("docker: not running")

// ErrNotInstalled says that nothing listens on a Docker socket
// (errNothingListens) and that this Mac shows no trace of an installed
// Docker (installedTraces). A Mac with no Docker has no
// image to check, so the engine lists nothing for it. It wraps
// ErrNotRunning, so a caller that only asks whether Docker answers, such as
// the exit code 9 of docker-events, treats both alike.
var ErrNotInstalled = fmt.Errorf("%w: no Docker on this Mac", ErrNotRunning)

// pingTimeout bounds the whole Connect call, for every socket together. A
// Docker Desktop that hangs must not hold the scan (main design 11.1: use the
// API only if the socket answers within 2 s).
const pingTimeout = 2 * time.Second

// listTimeout bounds one list call after the ping answered, so that a daemon
// that stops answering later still cannot hang the scan.
const listTimeout = 30 * time.Second

// saveTimeout bounds the export of one image. An image of several gigabytes
// takes some time to stream, but a daemon that stalls must not hold the
// engine lock for ever.
const saveTimeout = 10 * time.Minute

// maxListBytes keeps a broken or hostile answer to a list call from using the
// engine's memory budget. A Mac with a thousand images answers with far less.
const maxListBytes = 32 << 20

// Client talks to one Docker daemon over its Unix socket.
type Client struct {
	socket string
	http   *http.Client
	// inspectTimeout bounds all the image inspects of one Images call
	// together; zero is listTimeout. A test sets it short.
	inspectTimeout time.Duration
}

// Image is one local image. Digest is the registry digest of the image
// ("sha256:..."), or "" for an image that was built on the Mac and never
// pushed or pulled. Size is in bytes, as the daemon reports it.
//
// Digests holds every RepoDigests entry whole ("name@sha256:..."); Digest is
// the digest part of the first one. Source is the value of the label
// org.opencontainers.image.source, "" when absent. The only other label text
// that is kept is the Compose project and service of ComposeProject and
// ComposeService; the folder and files labels are kept as a fact only.
type Image struct {
	ID      string
	Digest  string
	Digests []string
	Tags    []string
	Size    int64
	Source  string
	// ComposeLabels says that the image itself carries the Compose label of
	// a project folder or of its config files. A container inherits every
	// LABEL of its image, so its Compose labels then may come from the image
	// and not from Compose: they are not trusted (anti-goal 1 of the Docker
	// group design, R561). Only the fact is kept, never the text of the
	// label.
	ComposeLabels bool
	// LastTagTime is when Docker last set a tag on the image, the zero time
	// when unknown (no tag, a failed inspect, or Docker's own zero time;
	// R688).
	LastTagTime time.Time
	// BuiltHere says that Docker records a local build of the image and no
	// pull (Identity of GET /images/{id}/json, API 1.50 and later). A
	// containerd image store gives every image a RepoDigest, a local build
	// too, so the digest alone cannot tell a build from a pull (R562, R575).
	BuiltHere bool
	// PulledFrom holds the repository names of the pulls that Docker records
	// for the image, in the normal form of NormalizeRef without a tag.
	PulledFrom []string
	// ComposeProject and ComposeService are the Compose labels of the image
	// as Compose writes them on an image that it builds, read from the list.
	// They are only compared with the labels of a container, the tags of the
	// image and the services of a file (linkByLabel); the text never
	// reaches a use, a command or the output.
	ComposeProject, ComposeService string
}

// Container is one container in any state and the ports it maps. State is as
// the daemon says it (running, exited, created, paused). ImageRef is the
// reference that the container was started from. Project, WorkingDir and
// ConfigFiles are the Compose labels of the container. Mounts, NetworkMode
// and Privileged describe the host access of the container, used by passive
// Network leak-surface checks.
type Container struct {
	ID          string
	Name        string
	State       string
	ImageRef    string
	ImageID     string
	Project     string
	WorkingDir  string
	ConfigFiles string
	Ports       []Port
	Mounts      []Mount
	NetworkMode string
	Privileged  bool
}

// Mount is one filesystem mount reported by Docker on a container. For a bind
// mount, Type is "bind" and Source is the host path on the Mac.
type Mount struct {
	Type        string
	Source      string
	Destination string
	RW          bool
}

// Port is one port mapping of a container. PublicPort is 0 when the port is
// only exposed inside Docker and not published on the Mac.
type Port struct {
	IP         string
	PublicPort int
}

// Connect finds the Docker socket and checks that the daemon answers. home is
// the person's home folder. It returns an error that wraps ErrNotRunning when
// no socket answers within pingTimeout, and ErrNotInstalled when, besides,
// nothing listens on any socket and the Mac shows no trace of Docker.
func Connect(ctx context.Context, home string) (*Client, error) {
	host := os.Getenv("DOCKER_HOST")
	c, err := connect(ctx, socketCandidates(host, home), pingTimeout)
	if errors.Is(err, errNothingListens) && !installed(host, installedTraces("/", home)) {
		return nil, ErrNotInstalled
	}
	return c, err
}

// errNothingListens says that no socket exists, or that each one refused the
// connection, as the socket file that a quit or removed Docker Desktop
// leaves does. A socket that took the connection and then hung, failed or
// refused access has something behind it, so it is never proof that Docker
// is absent.
var errNothingListens = errors.New("nothing listens on a Docker socket")

// installedTraces lists the files of a Docker that is installed, running or
// not: Docker Desktop, OrbStack and Rancher Desktop in either Applications
// folder, and the docker command of Homebrew, of Docker Desktop, of OrbStack
// and of Rancher Desktop, which may be the only trace when the app is
// elsewhere. Colima uses the docker command of Homebrew. root is "/"
// outside the tests. A socket file is no trace: Docker Desktop leaves it
// both when it quits and when its app goes to the Trash, so it cannot tell
// the two apart. With no home folder only the traces of root are read,
// because a relative path would be read in the working folder.
func installedTraces(root, home string) []string {
	out := []string{
		filepath.Join(root, "usr", "local", "bin", "docker"), filepath.Join(root, "opt", "homebrew", "bin", "docker"),
	}
	apps := []string{"Docker.app", "OrbStack.app", "Rancher Desktop.app"}
	for _, app := range apps {
		out = append(out, filepath.Join(root, "Applications", app))
	}
	if home == "" {
		return out
	}
	for _, app := range apps {
		out = append(out, filepath.Join(home, "Applications", app))
	}
	return append(out,
		filepath.Join(home, ".docker", "bin", "docker"),
		filepath.Join(home, ".orbstack", "bin", "docker"),
		filepath.Join(home, ".rd", "bin", "docker"),
	)
}

// installed says whether Docker may be on this Mac: a DOCKER_HOST of any
// kind, or a trace that exists. A trace is followed when it is a link,
// because a removed Docker Desktop leaves the links of its docker command
// into the app that is gone. A path that cannot be checked for another
// reason counts as present, so a doubt keeps the line "Docker was not
// running".
func installed(dockerHost string, traces []string) bool {
	if dockerHost != "" {
		return true
	}
	for _, p := range traces {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// socketCandidates lists the sockets to try, in order. DOCKER_HOST is honoured
// only for a unix:// address: a tcp:// or ssh:// host can be another machine,
// and asking it about images would send the inventory off the Mac
// (docs/conventions/inventory-stays-on-the-mac.md). Docker Desktop puts its
// socket in the home folder; /var/run/docker.sock exists only when its
// "default socket" setting is on, or for another runtime that links it.
func socketCandidates(dockerHost, home string) []string {
	var out []string
	if p, ok := strings.CutPrefix(dockerHost, "unix://"); ok && p != "" {
		out = append(out, p)
	}
	out = append(out, filepath.Join(home, ".docker", "run", "docker.sock"), "/var/run/docker.sock")
	return out
}

// connect tries each socket in order and returns a client for the first that
// answers GET /_ping. The timeout covers all the attempts together; the
// tests pass a short one instead of waiting for the real two seconds. The
// error also wraps errNothingListens when no socket exists or each one
// refused the connection.
func connect(ctx context.Context, sockets []string, timeout time.Duration) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	lastErr := errors.New("no Docker socket found")
	nothing := true
	for _, sock := range sockets {
		if _, err := os.Stat(sock); err != nil {
			nothing = nothing && errors.Is(err, fs.ErrNotExist)
			continue
		}
		c := newClient(sock)
		if err := c.ping(ctx); err != nil {
			lastErr = fmt.Errorf("%s: %w", sock, err)
			nothing = nothing && errors.Is(err, syscall.ECONNREFUSED)
			continue
		}
		return c, nil
	}
	if nothing {
		return nil, fmt.Errorf("%w: %w: %v", ErrNotRunning, errNothingListens, lastErr)
	}
	return nil, fmt.Errorf("%w: %v", ErrNotRunning, lastErr)
}

func newClient(sock string) *Client {
	var d net.Dialer
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return d.DialContext(ctx, "unix", sock)
		},
		// The socket is local; a proxy from the environment must never see
		// these requests.
		Proxy: nil,
	}
	return &Client{socket: sock, http: &http.Client{Transport: tr}}
}

// get sends one request to the daemon. The host part of the URL is ignored by
// the Unix socket dialer. The paths are unversioned, so the daemon answers
// with its own API version; the fields read here have not changed in years.
func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: status %d", path, resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) ping(ctx context.Context) error {
	resp, err := c.get(ctx, "/_ping")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Reading the body proves the daemon answers, not just that something
	// accepted the connection and sent headers.
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	return err
}

func (c *Client) getJSON(ctx context.Context, path string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxListBytes)).Decode(v); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

// composeFolderLabels are the Compose labels that name the folder and the
// files of an up -d command (projectUp in internal/things). Compose puts
// them on the containers that it starts, never on an image that it builds:
// it labels a built image with the project, the service and its version
// only, so those labels on an image say nothing (controller ruling on Task
// 7, fix round 2).
var composeFolderLabels = []string{"com.docker.compose.project.working_dir", "com.docker.compose.project.config_files"}

// Images lists the local images (GET /images/json).
func (c *Client) Images(ctx context.Context) ([]Image, error) {
	var raw []struct {
		ID          string            `json:"Id"`
		RepoTags    []string          `json:"RepoTags"`
		RepoDigests []string          `json:"RepoDigests"`
		Size        int64             `json:"Size"`
		Labels      map[string]string `json:"Labels"`
	}
	if err := c.getJSON(ctx, "/images/json", &raw); err != nil {
		return nil, fmt.Errorf("docker: list images: %w", err)
	}
	// One deadline bounds every inspect of the list together: a daemon that
	// stalls costs the scan one wait under the engine lock, not one for each
	// image. An inspect after the deadline gives the zero time, which only
	// keeps the rules of R688 from applying.
	ictx, cancel := context.WithTimeout(ctx, c.inspectBound())
	defer cancel()
	out := make([]Image, 0, len(raw))
	for _, r := range raw {
		img := Image{
			ID: r.ID, Size: r.Size, Source: r.Labels["org.opencontainers.image.source"],
			ComposeProject: r.Labels["com.docker.compose.project"], ComposeService: r.Labels["com.docker.compose.service"],
		}
		// A Compose folder label on the image makes the labels of its
		// containers untrusted (Image.ComposeLabels). Only the fact is kept.
		for _, l := range composeFolderLabels {
			if _, ok := r.Labels[l]; ok {
				img.ComposeLabels = true
			}
		}
		for _, t := range r.RepoTags {
			// Docker lists an image without a tag as "<none>:<none>".
			if t != "" && t != "<none>:<none>" {
				img.Tags = append(img.Tags, t)
			}
		}
		for _, d := range r.RepoDigests {
			if _, dg, ok := strings.Cut(d, "@"); ok {
				if img.Digest == "" {
					img.Digest = dg
				}
				img.Digests = append(img.Digests, d)
			}
		}
		if len(img.Tags) > 0 {
			c.inspectImage(ictx, &img)
		}
		out = append(out, img)
	}
	return out, nil
}

// inspectBound is the one deadline of the inspects of an Images call.
func (c *Client) inspectBound() time.Duration {
	if c.inspectTimeout > 0 {
		return c.inspectTimeout
	}
	return listTimeout
}

// inspectImage reads what one image holds that the list does not
// (GET /images/{id}/json, one request): Metadata.LastTagTime and the Identity
// of Docker 1.50 and later. It never fails
// the list: any error gives an image with none of these facts, and the rules
// that use them then do not apply (R688); an answer with no Identity (an
// older Docker) gives no BuiltHere and no PulledFrom, so the rules of the
// digest keep working as before. That is also the cost on a containerd image
// store that is too old for Identity: a local build still looks pulled.
// Identity is read apart from the rest, so that a shape that Flare does not
// know costs only the Identity facts.
func (c *Client) inspectImage(ctx context.Context, img *Image) {
	var info struct {
		Metadata struct {
			LastTagTime time.Time
		}
		Identity json.RawMessage
	}
	if err := c.getJSON(ctx, "/images/"+url.PathEscape(img.ID)+"/json", &info); err != nil {
		return
	}
	img.LastTagTime = info.Metadata.LastTagTime
	var id struct {
		Build []json.RawMessage
		Pull  []struct{ Repository string }
	}
	if len(info.Identity) == 0 || json.Unmarshal(info.Identity, &id) != nil {
		return
	}
	for _, p := range id.Pull {
		if p.Repository == "" {
			// A pull that names no repository proves nothing about the
			// names of the tags.
			img.PulledFrom = nil
			return
		}
		name, _, _ := parseRef(p.Repository)
		if !slices.Contains(img.PulledFrom, name) {
			img.PulledFrom = append(img.PulledFrom, name)
		}
	}
	img.BuiltHere = len(id.Build) > 0 && len(id.Pull) == 0
}

// Containers lists the containers in every state (GET /containers/json?all=1),
// so that the use of an image is known also for a stopped container. Only a
// running container publishes a port, which exposureByImage checks, and only a
// running container is inspected for Privileged under one shared deadline so
// a slow daemon cannot stall the scan.
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	var raw []struct {
		ID         string            `json:"Id"`
		Names      []string          `json:"Names"`
		State      string            `json:"State"`
		Image      string            `json:"Image"`
		ImageID    string            `json:"ImageID"`
		Labels     map[string]string `json:"Labels"`
		HostConfig struct {
			NetworkMode string `json:"NetworkMode"`
		} `json:"HostConfig"`
		Mounts []struct {
			Type        string `json:"Type"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		Ports []struct {
			IP         string `json:"IP"`
			PublicPort int    `json:"PublicPort"`
		} `json:"Ports"`
	}
	if err := c.getJSON(ctx, "/containers/json?all=1", &raw); err != nil {
		return nil, fmt.Errorf("docker: list containers: %w", err)
	}
	ictx, cancel := context.WithTimeout(ctx, c.inspectBound())
	defer cancel()
	out := make([]Container, 0, len(raw))
	for _, r := range raw {
		ct := Container{
			ID: r.ID, State: r.State, ImageRef: r.Image, ImageID: r.ImageID,
			Project:     r.Labels["com.docker.compose.project"],
			WorkingDir:  r.Labels["com.docker.compose.project.working_dir"],
			ConfigFiles: r.Labels["com.docker.compose.project.config_files"],
			NetworkMode: r.HostConfig.NetworkMode,
		}
		if len(r.Names) > 0 {
			ct.Name = strings.TrimPrefix(r.Names[0], "/")
		}
		for _, m := range r.Mounts {
			ct.Mounts = append(ct.Mounts, Mount{
				Type: m.Type, Source: m.Source, Destination: m.Destination, RW: m.RW,
			})
		}
		for _, p := range r.Ports {
			ct.Ports = append(ct.Ports, Port{IP: p.IP, PublicPort: p.PublicPort})
		}
		if r.State == stateRunning && r.ID != "" {
			c.inspectContainer(ictx, &ct)
		}
		out = append(out, ct)
	}
	return out, nil
}

// inspectContainer reads HostConfig.Privileged for one running container
// (GET /containers/{id}/json), because /containers/json omits it. Any error
// leaves Privileged false so one failed inspect never drops the container list
// or its mounts.
func (c *Client) inspectContainer(ctx context.Context, ct *Container) {
	var info struct {
		HostConfig struct {
			Privileged bool `json:"Privileged"`
		} `json:"HostConfig"`
	}
	if err := c.getJSON(ctx, "/containers/"+url.PathEscape(ct.ID)+"/json", &info); err != nil {
		return
	}
	ct.Privileged = info.HostConfig.Privileged
}

// saveImage writes the image as a "docker save" tarball to w
// (GET /images/{id}/get). It saves by image ID, so a tag that moves between
// the list and the save cannot swap in another image.
func (c *Client) saveImage(ctx context.Context, id string, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, saveTimeout)
	defer cancel()
	resp, err := c.get(ctx, "/images/"+url.PathEscape(id)+"/get")
	if err != nil {
		return fmt.Errorf("docker: save image %s: %w", id, err)
	}
	defer resp.Body.Close()
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("docker: save image %s: %w", id, err)
	}
	return nil
}
