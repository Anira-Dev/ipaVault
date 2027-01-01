package unicorn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	mirrorHedgeDelay         = 1800 * time.Millisecond
	mirrorResponseHeaderWait = 10 * time.Second
	mirrorIdleStallTimeout   = 20 * time.Second
	mirrorPerAttemptTimeout  = 3 * time.Minute
)

// artifactCandidateURLs returns the official upstream URL first, followed by
// high-availability mirror URLs for users in regions where GitHub Releases,
// PyPI, or MSYS2 direct downloads frequently time out. Every downloaded archive
// and extracted binary is still strictly verified against the pinned SHA-256
// digests before use.
func artifactCandidateURLs(officialURL string) []string {
	urls := []string{officialURL}

	switch {
	case strings.HasPrefix(officialURL, "https://github.com/"):
		urls = append(urls,
			"https://edgeone.gh-proxy.org/"+officialURL,
			"https://ghfile.geekertao.top/"+officialURL,
			"https://cdn.gh-proxy.org/"+officialURL,
			"https://hk.gh-proxy.org/"+officialURL,
			"https://gh-proxy.org/"+officialURL,
			"https://ghproxy.net/"+officialURL,
		)
	case strings.HasPrefix(officialURL, "https://files.pythonhosted.org/packages/"):
		rest := strings.TrimPrefix(officialURL, "https://files.pythonhosted.org/packages/")
		urls = append(urls,
			"https://mirrors.aliyun.com/pypi/packages/"+rest,
			"https://pypi.tuna.tsinghua.edu.cn/packages/"+rest,
		)
	case strings.HasPrefix(officialURL, "https://mirror.msys2.org/"):
		rest := strings.TrimPrefix(officialURL, "https://mirror.msys2.org/")
		urls = append(urls,
			"https://mirrors.ustc.edu.cn/msys2/"+rest,
			"https://mirrors.tuna.tsinghua.edu.cn/msys2/"+rest,
		)
	}

	return urls
}

func clientWithHeaderTimeout(base *http.Client) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	// Preserve custom transports (such as httptest.Server clients in unit tests).
	if base.Transport != nil {
		cp := *base
		return &cp
	}
	var tr *http.Transport
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = def.Clone()
	} else {
		tr = &http.Transport{}
	}
	if tr.ResponseHeaderTimeout == 0 || tr.ResponseHeaderTimeout > mirrorResponseHeaderWait {
		tr.ResponseHeaderTimeout = mirrorResponseHeaderWait
	}
	cp := *base
	cp.Transport = tr
	return &cp
}

// downloadArtifactFromCandidates tries the official URL first with a staggered
// hedge to the primary mirror after mirrorHedgeDelay, then falls back cleanly
// through any remaining mirrors if a download or SHA-256 verification fails.
func downloadArtifactFromCandidates(
	ctx context.Context,
	directory string,
	selected artifact,
	urls []string,
	client *http.Client,
	hedgeDelay time.Duration,
	perAttemptTimeout time.Duration,
) (string, error) {
	if len(urls) == 0 {
		return "", errors.New("no download URLs available for Unicorn artifact")
	}
	if len(urls) == 1 {
		return downloadArtifactFromURL(ctx, directory, selected, urls[0], client)
	}

	dlClient := clientWithHeaderTimeout(client)

	// Stage 1: Staggered hedge between official URL (urls[0]) and first mirror (urls[1]).
	// Overseas/proxied users finish purely via official URL; direct China users switch
	// seamlessly to the domestic mirror after hedgeDelay without waiting on a dead socket.
	if path, err := raceTwoCandidates(ctx, directory, selected, urls[0], urls[1], dlClient, hedgeDelay, perAttemptTimeout); err == nil {
		return path, nil
	} else if ctx.Err() != nil {
		return "", err
	} else {
		lastErr := err
		// Stage 2: Sequential fallback across remaining mirrors.
		for _, candidate := range urls[2:] {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			attemptCtx, cancel := context.WithTimeout(ctx, perAttemptTimeout)
			path, attemptErr := downloadArtifactFromURL(attemptCtx, directory, selected, candidate, dlClient)
			cancel()
			if attemptErr == nil {
				return path, nil
			}
			lastErr = attemptErr
		}
		return "", fmt.Errorf("%w (all %d download mirrors failed)", lastErr, len(urls))
	}
}

func raceTwoCandidates(
	ctx context.Context,
	directory string,
	selected artifact,
	primaryURL string,
	mirrorURL string,
	client *http.Client,
	hedgeDelay time.Duration,
	perAttemptTimeout time.Duration,
) (string, error) {
	type outcome struct {
		path string
		err  error
	}

	raceCtx, raceCancel := context.WithCancel(ctx)
	defer raceCancel()

	results := make(chan outcome, 2)
	launch := func(u string) {
		go func() {
			attemptCtx, cancel := context.WithTimeout(raceCtx, perAttemptTimeout)
			defer cancel()
			p, err := downloadArtifactFromURL(attemptCtx, directory, selected, u, client)
			results <- outcome{path: p, err: err}
		}()
	}

	launch(primaryURL)
	started := 1
	var firstErr error

	// Wait up to hedgeDelay for primaryURL to finish or fail before starting mirrorURL.
	timer := time.NewTimer(hedgeDelay)
	select {
	case res := <-results:
		timer.Stop()
		if res.err == nil {
			return res.path, nil
		}
		firstErr = res.err
		if ctx.Err() != nil {
			return "", res.err
		}
		launch(mirrorURL)
		started = 2
	case <-timer.C:
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		launch(mirrorURL)
		started = 2
	case <-ctx.Done():
		timer.Stop()
		return "", ctx.Err()
	}

	remaining := started
	if firstErr != nil {
		remaining = 1
	}

	var winnerPath string
	var lastErr = firstErr
	for i := 0; i < remaining; i++ {
		res := <-results
		if res.err == nil {
			if winnerPath == "" {
				winnerPath = res.path
				raceCancel()
			} else {
				_ = os.Remove(res.path)
			}
		} else {
			lastErr = res.err
		}
	}
	if winnerPath != "" {
		return winnerPath, nil
	}
	return "", lastErr
}

// stallGuardReader cancels an in-flight download only when no bytes arrive for
// idleTimeout, allowing slow but healthy connections to finish instead of being
// terminated mid-transfer by a short wall-clock deadline.
type stallGuardReader struct {
	r           io.Reader
	idleTimeout time.Duration
	mu          sync.Mutex
	timer       *time.Timer
	stopped     bool
}

func newStallGuardReader(r io.Reader, idleTimeout time.Duration, onStall func()) (io.Reader, func()) {
	if idleTimeout <= 0 || onStall == nil {
		return r, func() {}
	}
	g := &stallGuardReader{
		r:           r,
		idleTimeout: idleTimeout,
		timer:       time.AfterFunc(idleTimeout, onStall),
	}
	stop := func() {
		g.mu.Lock()
		g.stopped = true
		if g.timer != nil {
			g.timer.Stop()
		}
		g.mu.Unlock()
	}
	return g, stop
}

func (g *stallGuardReader) Read(p []byte) (int, error) {
	n, err := g.r.Read(p)
	if n > 0 {
		g.mu.Lock()
		if !g.stopped && g.timer != nil {
			g.timer.Reset(g.idleTimeout)
		}
		g.mu.Unlock()
	}
	return n, err
}
