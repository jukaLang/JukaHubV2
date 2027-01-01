package main

// browser_compression.go — a browser's Accept-Encoding, decoded in process.
//
// Until now every page request advertised only "gzip": Go's net/http adds it
// automatically when a request carries no Accept-Encoding, and decodes the
// answer itself. A desktop or WPE browser also offers Brotli, and sites that
// have it send it: Instagram's Explore HTML arrives 20% smaller as Brotli than
// as gzip, and its script bundles are smaller too. On the handheld's Wi-Fi that
// is fewer bytes in the time a page spends waiting for its document, style
// sheets and scripts.
//
// The wrapper below sits in front of both browser transports — the shared one
// for documents, style sheets, pictures and fonts, and the guarded one page
// scripts use for their fetches and script downloads. When the caller left
// Accept-Encoding unset (a Range request and a HEAD keep their plain encoding
// rules, as in net/http) it offers "gzip, deflate, br" and decodes whichever
// of the three comes back. The decoded body carries no Content-Encoding and
// Content-Length, the same shape net/http's own gzip handling produces, so the
// callers that read the body, its size and its cache validators do not change.

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
)

// browserAcceptEncoding is the encoding list every browser request offers.
const browserAcceptEncoding = "gzip, deflate, br"

// browserEncodingTransport adds browserAcceptEncoding to a request that has no
// Accept-Encoding of its own, and decodes the response when it does.
type browserEncodingTransport struct {
	base http.RoundTripper
}

// browserCompressedTransport wraps base with browser's encoding negotiation.
func browserCompressedTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if _, ok := base.(*browserEncodingTransport); ok {
		return base
	}
	return &browserEncodingTransport{base: base}
}

func (t *browserEncodingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	started := time.Now()
	negotiate := req.Header.Get("Accept-Encoding") == "" &&
		req.Header.Get("Range") == "" && req.Method != http.MethodHead
	send := req
	if negotiate {
		send = req.Clone(req.Context())
		send.Header.Set("Accept-Encoding", browserAcceptEncoding)
	}
	resp, err := t.base.RoundTrip(send)
	if err != nil {
		// Dev tools records the failure; the wire time stands in for a status.
		brwDevLogWire(req, nil, err, time.Since(started))
		return nil, err
	}
	var out *http.Response
	if !negotiate {
		out = resp
	} else if out, err = browserDecodeResponse(resp); err != nil {
		return nil, err
	}
	brwDevLogWire(req, out, nil, time.Since(started))
	return out, nil
}

// browserInflater creates its gzip or deflate decoder on the first Read, so a
// redirect or error answer that names an encoding but has no body is not a
// failed request. "deflate" is accepted with or without its zlib header, as
// browsers accept it.
type browserInflater struct {
	src  io.Reader
	gzip bool
	r    io.Reader
	err  error
}

func (z *browserInflater) Read(p []byte) (int, error) {
	if z.r == nil && z.err == nil {
		z.r, z.err = z.open()
	}
	if z.err != nil {
		return 0, z.err
	}
	return z.r.Read(p)
}

func (z *browserInflater) open() (io.Reader, error) {
	br := bufio.NewReader(z.src)
	head, err := br.Peek(2)
	if len(head) == 0 {
		return nil, err // io.EOF for an empty body
	}
	if z.gzip {
		return gzip.NewReader(br)
	}
	if len(head) == 2 && head[0]&0x0f == 8 && (uint(head[0])<<8|uint(head[1]))%31 == 0 {
		return zlib.NewReader(br)
	}
	return flate.NewReader(br), nil
}

// browserDecodedBody reads a decoded stream and closes the decoder and the
// connection's body together.
type browserDecodedBody struct {
	r    io.Reader
	body io.ReadCloser
}

func (b *browserDecodedBody) Read(p []byte) (int, error) { return b.r.Read(p) }

func (b *browserDecodedBody) Close() error {
	return b.body.Close()
}

// browserDecodeResponse wraps resp.Body for a gzip, deflate or br
// Content-Encoding (one or a comma-separated chain of them). An empty or
// unknown encoding is returned untouched, as are responses that carry no body.
func browserDecodeResponse(resp *http.Response) (*http.Response, error) {
	if resp == nil || resp.Body == nil {
		return resp, nil
	}
	if resp.Request != nil && resp.Request.Method == http.MethodHead {
		return resp, nil
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified ||
		resp.StatusCode >= 100 && resp.StatusCode < 200 {
		return resp, nil
	}
	encoding := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding")))
	if encoding == "" || encoding == "identity" {
		return resp, nil
	}
	parts := strings.Split(encoding, ",")
	// Content-Encoding lists the codings in the order they were applied: the
	// last one is the outermost layer and is decoded first.
	for i := len(parts) - 1; i >= 0; i-- {
		name := strings.TrimSpace(parts[i])
		switch name {
		case "", "identity":
			continue
		case "gzip", "x-gzip", "deflate":
			resp.Body = &browserDecodedBody{r: &browserInflater{src: resp.Body, gzip: name != "deflate"}, body: resp.Body}
		case "br":
			resp.Body = &browserDecodedBody{r: brotli.NewReader(resp.Body), body: resp.Body}
		default:
			// An encoding the reader cannot decode: leave the answer as it
			// arrived rather than hand a caller bytes it cannot read.
			return resp, nil
		}
	}
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Content-Length")
	resp.ContentLength = -1
	resp.Uncompressed = true
	return resp, nil
}
