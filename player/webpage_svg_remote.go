package main

// webpage_svg_remote.go — remote <image> loading for inline SVG, SVG files and
// external sprite sheets. The image pass fetches the bytes before rasterising
// the SVG; the renderer resolves each href against the page or sheet base URL.

import (
	"context"
	"strings"
	"sync"
)

const (
	// webSVGMaxRemoteImages and webSVGMaxRemoteImageBytes bound the remote
	// pictures one page's SVGs may pull in.
	webSVGMaxRemoteImages     = 32
	webSVGMaxRemoteImageBytes = 16 << 20
	// webSVGMaxRemoteImageDepth bounds nested SVG <image> rasterisation.
	webSVGMaxRemoteImageDepth = 2
)

// webSVGImageRefs returns the href/xlink:href of every <image> in markup.
func webSVGImageRefs(markup string) []string {
	var out []string
	for i := 0; ; {
		j := webIndexFold(markup[i:], "<image")
		if j < 0 {
			break
		}
		at := i + j + len("<image")
		if at < len(markup) {
			c := markup[at]
			if c != ' ' && c != '\t' && c != '\r' && c != '\n' && c != '\f' && c != '/' && c != '>' {
				i = at
				continue
			}
		}
		gt := findTextBrowserTagEnd(markup, i+j+1)
		if gt < 0 {
			break
		}
		tag := markup[at:gt]
		i = gt + 1
		href := ""
		for _, a := range webParseAttrs(tag) {
			if a.name == "href" || a.name == "xlink:href" {
				href = strings.TrimSpace(a.value)
				break
			}
		}
		if href == "" || strings.HasPrefix(href, "#") {
			continue
		}
		out = append(out, href)
	}
	return out
}

type webSVGImageSource struct {
	base   string
	markup string
}

// fetchWebSVGImages fetches the remote pictures named by the page's inline
// SVGs, its SVG definition blocks and its external sprite sheets.
func fetchWebSVGImages(ctx context.Context, doc *webDocument, sprites map[string]string) map[string][]byte {
	if doc == nil {
		return nil
	}
	var sources []webSVGImageSource
	for _, src := range doc.SVGInline {
		sources = append(sources, webSVGImageSource{base: doc.URL, markup: src.Markup})
	}
	for _, markup := range doc.SVGDefs {
		sources = append(sources, webSVGImageSource{base: doc.URL, markup: markup})
	}
	for url, markup := range sprites {
		sources = append(sources, webSVGImageSource{base: url, markup: markup})
	}
	return webSVGFetchImagesFromSources(ctx, doc.URL, sources)
}

// webSVGFetchImagesFromSources fetches every remote <image> reference in the
// sources, keyed by resolved URL. A fetched SVG is scanned once more for its
// own pictures, so an SVG logo inside an SVG still draws.
func webSVGFetchImagesFromSources(ctx context.Context, pageURL string, sources []webSVGImageSource) map[string][]byte {
	out := make(map[string][]byte)
	if len(sources) == 0 {
		return out
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var mu sync.Mutex
	seen := make(map[string]bool)
	total := 0
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	var fetch func(base, ref string, depth int)
	fetch = func(base, ref string, depth int) {
		resolved := webSVGResolveSpriteRef(base, ref)
		if resolved == "" || strings.HasPrefix(strings.ToLower(resolved), "data:") {
			return
		}
		mu.Lock()
		if seen[resolved] || len(seen) >= webSVGMaxRemoteImages {
			mu.Unlock()
			return
		}
		seen[resolved] = true
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			body := webLoadImageBytes(ctx, pageURL, resolved, int64(webMaxImageBytes))
			if len(body) == 0 {
				return
			}
			mu.Lock()
			if total+len(body) > webSVGMaxRemoteImageBytes {
				mu.Unlock()
				return
			}
			total += len(body)
			out[resolved] = body
			mu.Unlock()
			if depth < webSVGMaxRemoteImageDepth && webSVGLooksLike(body) {
				for _, child := range webSVGImageRefs(string(body)) {
					fetch(resolved, child, depth+1)
				}
			}
		}()
	}
	for _, src := range sources {
		for _, ref := range webSVGImageRefs(src.markup) {
			fetch(src.base, ref, 0)
		}
	}
	wg.Wait()
	return out
}

// webRasterizeSVGWithRemoteImages fetches the pictures an SVG file names, then
// rasterises it with those pictures available.
func webRasterizeSVGWithRemoteImages(ctx context.Context, pageURL, base string, body []byte) ([]byte, webImageMeta, bool) {
	images := webSVGFetchImagesFromSources(ctx, pageURL, []webSVGImageSource{{base: base, markup: string(body)}})
	return webRasterizeSVG(body, webSVGOptions{Base: base, Images: images})
}
