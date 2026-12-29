// Package release gets the files of a release, from GitHub, another web server or a
// directory. None of these is trusted: the signature of the manifest and the SHA-256 in
// it decide.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ribotic/plugin-sdk/manifest"
)

// GitHub is where the releases of the ribotic organization are.
const GitHub = "https://github.com"

// ErrNotFound is the error for a release, or a file of it, that is not there.
var ErrNotFound = errors.New("not found")

// Source is a place that holds the files of one release.
type Source struct {
	place string
	local bool
	agent string
}

// Latest is the newest release of a repository on the server base.
func Latest(base, repository, agent string) Source {
	return Source{place: base + "/" + repository + "/releases/latest/download/", agent: agent}
}

// Version is one release of a repository on the server base.
func Version(base, repository, version, agent string) Source {
	return Source{place: base + "/" + repository + "/releases/download/v" + version + "/", agent: agent}
}

// At is a release at an https address or in a directory.
func At(place, agent string) (Source, error) {
	if !strings.Contains(place, "://") {
		dir, err := filepath.Abs(place)
		return Source{place: dir, local: true}, err
	}
	u, err := url.Parse(place)
	if err != nil {
		return Source{}, err
	}
	if err := secure(u); err != nil {
		return Source{}, err
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return Source{}, errors.New("want an address of a directory, without a login or a query")
	}
	return Source{place: strings.TrimSuffix(place, "/") + "/", agent: agent}, nil
}

func (s Source) String() string { return s.place }

// secure refuses an address without TLS, except on this machine.
func secure(u *url.URL) error {
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("%s://%s: want https", u.Scheme, u.Host)
}

var client = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ForceAttemptHTTP2:     true,
	},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("more than 5 redirects")
		}
		return secure(r.URL)
	},
}

func (s Source) open(ctx context.Context, name string) (io.ReadCloser, error) {
	if s.local {
		f, err := os.Open(filepath.Join(s.place, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", filepath.Join(s.place, name), ErrNotFound)
		}
		return f, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, s.place+name, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", s.agent)
	resp, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.Body, nil
	case http.StatusNotFound:
		err = ErrNotFound
	default:
		err = errors.New(resp.Status)
	}
	return nil, errors.Join(fmt.Errorf("%s%s: %w", s.place, name, err), resp.Body.Close())
}

// Read returns a small file of the release.
func (s Source) Read(ctx context.Context, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	body, err := s.open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, manifest.MaxSize+1))
	if err == nil && len(data) > manifest.MaxSize {
		err = fmt.Errorf("%s%s is larger than %d bytes", s.place, name, manifest.MaxSize)
	}
	return data, err
}

// Save writes a program of the release to the new file, which can run only when it is
// the program in the manifest.
func (s Source) Save(ctx context.Context, p manifest.Program, file string) (err error) {
	body, err := s.open(ctx, p.File)
	if err != nil {
		return err
	}
	defer body.Close()
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(file))
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, p.Size+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := compare(p, n, h.Sum(nil)); err != nil {
		return fmt.Errorf("%s: %w", s, err)
	}
	return os.Chmod(file, 0o755)
}

// Check compares a program on disk with the manifest.
func Check(p manifest.Program, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return err
	}
	return compare(p, n, h.Sum(nil))
}

func compare(p manifest.Program, size int64, sum []byte) error {
	if size != p.Size || hex.EncodeToString(sum) != p.SHA256 {
		return fmt.Errorf("%s is not the program in the signed manifest", p.File)
	}
	return nil
}
