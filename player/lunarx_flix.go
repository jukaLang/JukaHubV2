package main

// lunarx_flix.go — resolving a FlixCloud embed (the player Lunar's third-party
// provider serves) to HLS playlists the video player can read.
//
// FlixCloud serves every playlist XOR-obfuscated with a per-video key and
// encrypts the HLS segments with AES-128. The embed page carries a tiny WASM
// module that derives the key material; this file runs that module with a
// minimal interpreter (the same instruction subset FlixCloud's own JavaScript
// fallback supports) and registers the playlists with the media relay, which
// decrypts them on the fly and adds the Referer the segment CDN asks for.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

const (
	lunarxFlixHost    = "flixcloud.cc"
	lunarxFlixReferer = "https://flixcloud.cc/"
)

var lunarxHTTPClient = &http.Client{Timeout: 30 * time.Second}

// lunarxFlixCloudEmbed reports an embed address on FlixCloud's player.
func lunarxFlixCloudEmbed(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host != lunarxFlixHost && !strings.HasSuffix(host, "."+lunarxFlixHost) {
		return "", false
	}
	if !strings.HasPrefix(u.Path, "/e/") || len(strings.TrimPrefix(u.Path, "/e/")) == 0 {
		return "", false
	}
	return u.String(), true
}

// lunarxResolveFlixCloud turns a FlixCloud embed into relay addresses for its
// video (and, when it is separate, audio) HLS playlists.
func lunarxResolveFlixCloud(ctx context.Context, embedURL string, maxHeight int) (videoURL, audioURL, title string, err error) {
	embed, err := url.Parse(embedURL)
	if err != nil {
		return "", "", "", err
	}
	basePath := strings.TrimSuffix(embed.Path, "/")
	dataURL := embed.Scheme + "://" + embed.Host + basePath + "/__data.json"
	if embed.RawQuery != "" {
		dataURL += "?" + embed.RawQuery
	}
	dataBody, status, err := lunarxHTTPGet(ctx, dataURL, map[string]string{
		"Accept":  "application/json",
		"Referer": embedURL,
	}, 4<<20)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud data: %w", err)
	}
	if status != http.StatusOK {
		return "", "", "", fmt.Errorf("flixcloud data: HTTP %d", status)
	}
	root, err := lunarxParseFlixData(dataBody)
	if err != nil {
		return "", "", "", err
	}
	seed, _ := root["obfuscation_seed"].(string)
	wPayloadB64, _ := root["w_payload"].(string)
	if seed == "" || wPayloadB64 == "" {
		return "", "", "", errors.New("flixcloud data: missing decryption fields")
	}
	fields := lunarxFlixFields(seed)
	tokenValue := ""
	for key, value := range root {
		if key == fields.tokenField {
			if s, ok := value.(string); ok && s != "" {
				tokenValue = s
			}
		}
	}
	if tokenValue == "" {
		return "", "", "", errors.New("flixcloud data: missing token reference")
	}
	cryptoData, _ := root["obfuscated_crypto_data"].(map[string]any)
	container, _ := cryptoData[fields.containerName].(map[string]any)
	array, _ := container[fields.arrayName].([]any)
	if len(array) == 0 {
		return "", "", "", errors.New("flixcloud data: missing crypto container")
	}
	entry, _ := array[0].(map[string]any)
	object, _ := entry[fields.objectName].(map[string]any)
	frag1B64, _ := object[fields.keyField].(string)
	ivB64, _ := object[fields.ivField].(string)
	keyFrag2B64, _ := root[fields.keyFrag2Field].(string)
	if frag1B64 == "" || ivB64 == "" || keyFrag2B64 == "" {
		return "", "", "", errors.New("flixcloud data: incomplete crypto fields")
	}
	frag1, err := base64.StdEncoding.DecodeString(frag1B64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud frag1: %w", err)
	}
	iv, err := base64.StdEncoding.DecodeString(ivB64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud iv: %w", err)
	}
	keyFrag2, err := base64.StdEncoding.DecodeString(keyFrag2B64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud key fragment: %w", err)
	}
	wPayload, err := base64.StdEncoding.DecodeString(wPayloadB64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud wasm: %w", err)
	}
	if len(seed) < 8 {
		return "", "", "", errors.New("flixcloud data: short obfuscation seed")
	}
	seedValue, err := strconv.ParseUint(seed[:8], 16, 32)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud seed: %w", err)
	}
	tokenURL := "https://" + lunarxFlixHost + "/api/m3u8/" + url.PathEscape(tokenValue)
	tokenBody, status, err := lunarxHTTPGet(ctx, tokenURL, map[string]string{
		"Accept":  "application/json",
		"Referer": embedURL,
		"Origin":  "https://" + lunarxFlixHost,
	}, 1<<20)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud token: %w", err)
	}
	if status != http.StatusOK {
		return "", "", "", fmt.Errorf("flixcloud token: HTTP %d", status)
	}
	var token map[string]any
	if err := json.Unmarshal(tokenBody, &token); err != nil {
		return "", "", "", fmt.Errorf("flixcloud token: %w", err)
	}
	encryptedB64, _ := token[lunarxShaHex(tokenValue + "vid")[:10]].(string)
	keyTokenB64, _ := token[lunarxShaHex(tokenValue + "key")[:10]].(string)
	if encryptedB64 == "" || keyTokenB64 == "" {
		return "", "", "", errors.New("flixcloud token: incomplete response")
	}
	encrypted, err := base64.StdEncoding.DecodeString(encryptedB64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud token payload: %w", err)
	}
	keyToken, err := base64.StdEncoding.DecodeString(keyTokenB64)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud token key: %w", err)
	}
	keyMaterial, playlistKey, err := lunarxFlixWasmKeys(wPayload, uint32(seedValue), frag1, keyFrag2, keyToken)
	if err != nil {
		return "", "", "", err
	}
	derived := pbkdf2.Key(keyMaterial, []byte(seed), 1000, 32, sha256.New)
	for i := range derived {
		derived[i] ^= seed[i%len(seed)]
	}
	aesKey := sha256.Sum256(derived)
	manifestURL, err := lunarxAESDecrypt(aesKey[:], iv, encrypted)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud manifest: %w", err)
	}
	manifestURL = strings.TrimSpace(manifestURL)
	if !strings.HasPrefix(manifestURL, "https://") && !strings.HasPrefix(manifestURL, "http://") {
		return "", "", "", errors.New("flixcloud manifest: decrypted address is not a URL")
	}
	masterBody, status, err := lunarxHTTPGet(ctx, manifestURL, map[string]string{
		"Referer": lunarxFlixReferer,
		"Accept":  "*/*",
	}, 8<<20)
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud playlist: %w", err)
	}
	if status != http.StatusOK {
		return "", "", "", fmt.Errorf("flixcloud playlist: HTTP %d", status)
	}
	master, err := lunarxDecryptFlixPlaylist(masterBody, playlistKey)
	if err != nil {
		return "", "", "", err
	}
	base, err := url.Parse(manifestURL)
	if err != nil {
		return "", "", "", err
	}
	videoPlaylist, audioPlaylist, err := lunarxParseFlixMaster(master, base, maxHeight)
	if err != nil {
		return "", "", "", err
	}
	relay, err := mediaRelay()
	if err != nil {
		return "", "", "", fmt.Errorf("flixcloud relay: %w", err)
	}
	opts := mediaRelayRouteOptions{xorKey: playlistKey, referer: lunarxFlixReferer}
	videoURL = relay.urlForWithOptions(videoPlaylist, opts)
	if audioPlaylist != "" {
		audioURL = relay.urlForWithOptions(audioPlaylist, opts)
	}
	if t, ok := root["video_title"].(string); ok {
		title = strings.TrimSpace(t)
	}
	return videoURL, audioURL, title, nil
}

// lunarxParseFlixData unflattens the SvelteKit __data.json page payload.
func lunarxParseFlixData(body []byte) (map[string]any, error) {
	var parsed struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("flixcloud data: %w", err)
	}
	var data []any
	for i := len(parsed.Nodes) - 1; i >= 0; i-- {
		var node struct {
			Type string `json:"type"`
			Data []any  `json:"data"`
		}
		if json.Unmarshal(parsed.Nodes[i], &node) == nil && node.Type == "data" && len(node.Data) > 0 {
			data = node.Data
			break
		}
	}
	if len(data) == 0 {
		return nil, errors.New("flixcloud data: no data node")
	}
	root, ok := lunarxSvelteResolve(data, 0).(map[string]any)
	if !ok {
		return nil, errors.New("flixcloud data: unexpected root")
	}
	return root, nil
}

// lunarxSvelteResolve resolves one devalue reference index in the flattened
// SvelteKit data array. Values inside containers are references; a primitive
// stored at an index is the literal value it resolves to.
func lunarxSvelteResolve(data []any, idx int) any {
	if idx < 0 || idx >= len(data) {
		return nil
	}
	raw := data[idx]
	switch value := raw.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, ref := range value {
			if n, ok := ref.(float64); ok {
				out[key] = lunarxSvelteResolve(data, int(n))
			} else {
				out[key] = ref
			}
		}
		return out
	case []any:
		if len(value) > 0 {
			if kind, ok := value[0].(string); ok {
				switch kind {
				case "Object", "null":
					if len(value) > 1 {
						if n, ok := value[1].(float64); ok {
							return lunarxSvelteResolve(data, int(n))
						}
					}
					return map[string]any{}
				default:
					return nil
				}
			}
			if n, ok := value[0].(float64); ok && int(n) == -7 {
				return []any{}
			}
		}
		out := make([]any, len(value))
		for i, ref := range value {
			if n, ok := ref.(float64); ok {
				if int(n) == -2 {
					continue
				}
				out[i] = lunarxSvelteResolve(data, int(n))
			} else {
				out[i] = ref
			}
		}
		return out
	default:
		return value
	}
}

type lunarxFlixFieldNames struct {
	keyField      string
	ivField       string
	containerName string
	arrayName     string
	objectName    string
	tokenField    string
	keyFrag2Field string
}

func lunarxShaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func lunarxFlixFields(seed string) lunarxFlixFieldNames {
	e := seed
	for i := 0; i < 3; i++ {
		e = lunarxShaHex(e + strconv.Itoa(i))
	}
	r := e
	for i := 0; i < 3; i++ {
		r = lunarxShaHex(r + strconv.Itoa(i))
	}
	return lunarxFlixFieldNames{
		keyField:      "kf_" + e[8:16],
		ivField:       "ivf_" + e[16:24],
		containerName: "cd_" + e[24:32],
		arrayName:     "ad_" + e[32:40],
		objectName:    "od_" + e[40:48],
		tokenField:    e[48:64] + "_" + e[56:64],
		keyFrag2Field: r[0:16] + "_" + r[16:24],
	}
}

func lunarxAESDecrypt(key, iv, ciphertext []byte) (string, error) {
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return "", errors.New("ciphertext length is not a multiple of the block size")
	}
	if len(iv) != aes.BlockSize {
		return "", errors.New("invalid IV length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ciphertext)
	pad := int(out[len(out)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(out) {
		return "", errors.New("invalid padding")
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return "", errors.New("invalid padding")
		}
	}
	return string(out[:len(out)-pad]), nil
}

func lunarxDecryptFlixPlaylist(body, key []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(body)
	if bytes.HasPrefix(trimmed, []byte("#EXTM3U")) {
		return body, nil
	}
	compact := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, string(trimmed))
	decoded, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(compact)
	}
	if err != nil {
		return nil, fmt.Errorf("flixcloud playlist: %w", err)
	}
	if bytes.HasPrefix(decoded, []byte("#EXTM3U")) {
		return decoded, nil
	}
	if len(key) == 0 {
		return nil, errors.New("flixcloud playlist: missing decryption key")
	}
	out := make([]byte, len(decoded))
	for i := range decoded {
		out[i] = decoded[i] ^ key[i%len(key)]
	}
	if !bytes.HasPrefix(out, []byte("#EXTM3U")) {
		return nil, errors.New("flixcloud playlist: decrypted payload is not an HLS playlist")
	}
	return out, nil
}

type lunarxVariant struct {
	url       string
	width     int
	height    int
	bandwidth int
}

func lunarxHLSAttrs(s string) map[string]string {
	out := map[string]string{}
	start := 0
	inQuote := false
	var quote byte
	add := func(part string) {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			return
		}
		key = strings.ToUpper(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		if key != "" {
			out[key] = value
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == quote {
				inQuote = false
			}
			continue
		}
		switch c {
		case '"':
			inQuote = true
			quote = c
		case ',':
			add(s[start:i])
			start = i + 1
		}
	}
	add(s[start:])
	return out
}

func lunarxResolvePlaylistRef(base *url.URL, ref string) string {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}

func lunarxParseFlixMaster(data []byte, base *url.URL, maxHeight int) (videoPlaylist, audioPlaylist string, err error) {
	var variants []lunarxVariant
	audioDefault := false
	hasSegment := false
	var pending *lunarxVariant
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			switch {
			case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
				attrs := lunarxHLSAttrs(strings.TrimPrefix(line, "#EXT-X-STREAM-INF:"))
				v := lunarxVariant{}
				if res := attrs["RESOLUTION"]; res != "" {
					wStr, hStr, ok := strings.Cut(strings.ToLower(res), "x")
					if ok {
						v.width, _ = strconv.Atoi(wStr)
						v.height, _ = strconv.Atoi(hStr)
					}
				}
				v.bandwidth, _ = strconv.Atoi(attrs["BANDWIDTH"])
				pending = &v
			case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
				attrs := lunarxHLSAttrs(strings.TrimPrefix(line, "#EXT-X-MEDIA:"))
				if strings.EqualFold(attrs["TYPE"], "AUDIO") && attrs["URI"] != "" {
					ref := lunarxResolvePlaylistRef(base, attrs["URI"])
					if ref != "" && (audioPlaylist == "" || (strings.EqualFold(attrs["DEFAULT"], "YES") && !audioDefault)) {
						audioPlaylist = ref
						audioDefault = strings.EqualFold(attrs["DEFAULT"], "YES")
					}
				}
			case strings.HasPrefix(line, "#EXTINF:"):
				hasSegment = true
			}
			continue
		}
		if pending != nil {
			if ref := lunarxResolvePlaylistRef(base, line); ref != "" {
				pending.url = ref
				variants = append(variants, *pending)
			}
			pending = nil
		}
	}
	if len(variants) > 0 {
		best := variants[0]
		if maxHeight > 0 {
			found := false
			for _, v := range variants {
				if v.height <= 0 || v.height > maxHeight {
					continue
				}
				if !found || v.height > best.height || (v.height == best.height && v.bandwidth > best.bandwidth) {
					best, found = v, true
				}
			}
			if !found {
				for _, v := range variants {
					if best.height == 0 || (v.height > 0 && v.height < best.height) || (v.height == best.height && v.bandwidth < best.bandwidth) {
						best = v
					}
				}
			}
		} else {
			for _, v := range variants {
				if v.height > best.height || (v.height == best.height && v.bandwidth > best.bandwidth) {
					best = v
				}
			}
		}
		return best.url, audioPlaylist, nil
	}
	if hasSegment {
		if base == nil {
			return "", "", errors.New("flixcloud playlist: missing base URL")
		}
		return base.String(), audioPlaylist, nil
	}
	return "", "", errors.New("flixcloud playlist: no playable streams")
}

// lunarxHTTPGet fetches one URL with a browser identity and bounded body.
func lunarxHTTPGet(ctx context.Context, rawURL string, headers map[string]string, maxBytes int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", browserChromeUserAgent)
	req.Header.Set("Accept", "*/*")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := lunarxHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if maxBytes <= 0 {
		maxBytes = 4 << 20
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(body)) > maxBytes {
		return nil, resp.StatusCode, errors.New("response too large")
	}
	return body, resp.StatusCode, nil
}

// ── The minimal WASM interpreter ───────────────────────────────────────────

type lunarxWasmType struct {
	params  int
	results int
}

type lunarxWasmFunc struct {
	params    int
	results   int
	locals    int
	start     int
	end       int
	blockEnds map[int]int
}

type lunarxWasmExport struct {
	kind  byte
	index int
}

type lunarxWasm struct {
	code      []byte
	types     []lunarxWasmType
	funcTypes []int
	globals   []uint32
	memory    []byte
	exports   map[string]lunarxWasmExport
	funcs     []lunarxWasmFunc
	pos       int
}

func lunarxReadU32(code []byte, pos *int, limit int) (uint32, error) {
	var value uint32
	var shift uint
	for {
		if *pos >= limit {
			return 0, io.ErrUnexpectedEOF
		}
		b := code[*pos]
		*pos++
		value |= uint32(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			return value, nil
		}
		if shift >= 35 {
			return 0, errors.New("invalid u32 LEB")
		}
	}
}

func lunarxReadS32(code []byte, pos *int, limit int) (int32, error) {
	var value uint32
	var shift uint
	for {
		if *pos >= limit {
			return 0, io.ErrUnexpectedEOF
		}
		b := code[*pos]
		*pos++
		value |= uint32(b&0x7f) << shift
		shift += 7
		if b&0x80 == 0 {
			if shift < 32 && b&0x40 != 0 {
				value |= ^uint32(0) << shift
			}
			return int32(value), nil
		}
		if shift >= 35 {
			return 0, errors.New("invalid s32 LEB")
		}
	}
}

func (w *lunarxWasm) u32() (uint32, error) { return lunarxReadU32(w.code, &w.pos, len(w.code)) }
func (w *lunarxWasm) s32() (int32, error)  { return lunarxReadS32(w.code, &w.pos, len(w.code)) }
func (w *lunarxWasm) byte() (byte, error) {
	if w.pos >= len(w.code) {
		return 0, io.ErrUnexpectedEOF
	}
	b := w.code[w.pos]
	w.pos++
	return b, nil
}

func lunarxScanWasmBlockEnds(code []byte, start, end int) (map[int]int, error) {
	pos := start
	var stack []int
	out := map[int]int{}
	for pos < end {
		op := code[pos]
		pos++
		switch {
		case op == 0x02 || op == 0x03:
			if pos >= end {
				return nil, io.ErrUnexpectedEOF
			}
			pos++
			stack = append(stack, pos)
		case op == 0x0b:
			if len(stack) > 0 {
				blockStart := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				out[blockStart] = pos
			}
		case op == 0x41:
			if _, err := lunarxReadS32(code, &pos, end); err != nil {
				return nil, err
			}
		case op == 0x0c || op == 0x0d || (op >= 0x20 && op <= 0x24):
			if _, err := lunarxReadU32(code, &pos, end); err != nil {
				return nil, err
			}
		case op == 0x2d || op == 0x3a:
			if _, err := lunarxReadU32(code, &pos, end); err != nil {
				return nil, err
			}
			if _, err := lunarxReadU32(code, &pos, end); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func lunarxParseWasm(payload []byte) (*lunarxWasm, error) {
	if len(payload) < 8 || string(payload[:4]) != "\x00asm" {
		return nil, errors.New("wasm: bad header")
	}
	w := &lunarxWasm{code: payload, exports: map[string]lunarxWasmExport{}, pos: 8}
	for w.pos < len(w.code) {
		section, err := w.byte()
		if err != nil {
			return nil, err
		}
		size, err := w.u32()
		if err != nil {
			return nil, err
		}
		end := w.pos + int(size)
		if end < w.pos || end > len(w.code) {
			return nil, errors.New("wasm: section out of bounds")
		}
		switch section {
		case 1:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				form, err := w.byte()
				if err != nil || form != 0x60 {
					return nil, errors.New("wasm: unsupported type form")
				}
				params, err := w.u32()
				if err != nil || w.pos+int(params) > end {
					return nil, errors.New("wasm: bad params")
				}
				w.pos += int(params)
				results, err := w.u32()
				if err != nil || w.pos+int(results) > end {
					return nil, errors.New("wasm: bad results")
				}
				w.pos += int(results)
				w.types = append(w.types, lunarxWasmType{params: int(params), results: int(results)})
			}
		case 3:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				idx, err := w.u32()
				if err != nil {
					return nil, err
				}
				w.funcTypes = append(w.funcTypes, int(idx))
			}
		case 5:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				flags, err := w.byte()
				if err != nil {
					return nil, err
				}
				minPages, err := w.u32()
				if err != nil {
					return nil, err
				}
				if flags&1 != 0 {
					if _, err := w.u32(); err != nil {
						return nil, err
					}
				}
				if minPages == 0 {
					minPages = 1
				}
				w.memory = make([]byte, int(minPages)*65536)
			}
		case 6:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				if _, err := w.byte(); err != nil { // value type
					return nil, err
				}
				if _, err := w.byte(); err != nil { // mutability
					return nil, err
				}
				op, err := w.byte()
				if err != nil || op != 0x41 {
					return nil, errors.New("wasm: unsupported global initializer")
				}
				value, err := w.s32()
				if err != nil {
					return nil, err
				}
				endOp, err := w.byte()
				if err != nil || endOp != 0x0b {
					return nil, errors.New("wasm: bad global initializer end")
				}
				w.globals = append(w.globals, uint32(value))
			}
		case 7:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				nameLen, err := w.u32()
				if err != nil || w.pos+int(nameLen) > end {
					return nil, errors.New("wasm: bad export name")
				}
				name := string(w.code[w.pos : w.pos+int(nameLen)])
				w.pos += int(nameLen)
				kind, err := w.byte()
				if err != nil {
					return nil, err
				}
				index, err := w.u32()
				if err != nil {
					return nil, err
				}
				w.exports[name] = lunarxWasmExport{kind: kind, index: int(index)}
			}
		case 10:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				bodySize, err := w.u32()
				if err != nil {
					return nil, err
				}
				bodyEnd := w.pos + int(bodySize)
				if bodyEnd < w.pos || bodyEnd > end {
					return nil, errors.New("wasm: bad function body")
				}
				groups, err := w.u32()
				if err != nil {
					return nil, err
				}
				locals := 0
				for g := 0; g < int(groups); g++ {
					n, err := w.u32()
					if err != nil {
						return nil, err
					}
					if _, err := w.byte(); err != nil {
						return nil, err
					}
					locals += int(n)
				}
				start := w.pos
				funcIdx := len(w.funcs)
				typeIdx := 0
				if funcIdx < len(w.funcTypes) {
					typeIdx = w.funcTypes[funcIdx]
				}
				if typeIdx >= len(w.types) {
					return nil, errors.New("wasm: missing function type")
				}
				ft := w.types[typeIdx]
				blockEnds, err := lunarxScanWasmBlockEnds(w.code, start, bodyEnd)
				if err != nil {
					return nil, err
				}
				w.funcs = append(w.funcs, lunarxWasmFunc{
					params: ft.params, results: ft.results, locals: locals,
					start: start, end: bodyEnd, blockEnds: blockEnds,
				})
				w.pos = bodyEnd
			}
		case 11:
			count, err := w.u32()
			if err != nil {
				return nil, err
			}
			for i := 0; i < int(count); i++ {
				mode, err := w.u32()
				if err != nil || mode != 0 {
					return nil, errors.New("wasm: unsupported data segment")
				}
				op, err := w.byte()
				if err != nil || op != 0x41 {
					return nil, errors.New("wasm: unsupported data offset")
				}
				offset, err := w.s32()
				if err != nil {
					return nil, err
				}
				endOp, err := w.byte()
				if err != nil || endOp != 0x0b {
					return nil, errors.New("wasm: bad data offset end")
				}
				dataLen, err := w.u32()
				if err != nil || w.pos+int(dataLen) > end {
					return nil, errors.New("wasm: bad data segment")
				}
				if int(offset) >= 0 && int(offset)+int(dataLen) <= len(w.memory) {
					copy(w.memory[int(offset):], w.code[w.pos:w.pos+int(dataLen)])
				}
				w.pos += int(dataLen)
			}
		}
		w.pos = end
	}
	return w, nil
}

func (w *lunarxWasm) call(name string, args []uint32) (uint32, error) {
	exp, ok := w.exports[name]
	if !ok || exp.kind != 0 || exp.index < 0 || exp.index >= len(w.funcs) {
		return 0, fmt.Errorf("wasm: export %q not found", name)
	}
	fn := w.funcs[exp.index]
	locals := make([]uint32, fn.params+fn.locals)
	copy(locals, args)
	stack := make([]uint32, 0, 32)
	type blockFrame struct {
		start  int
		loop   bool
		height int
	}
	blocks := make([]blockFrame, 0, 8)
	code := w.code
	e := fn.start
	pop := func() (uint32, bool) {
		if len(stack) == 0 {
			return 0, false
		}
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return v, true
	}
	for e < fn.end {
		op := code[e]
		e++
		switch op {
		case 0x02, 0x03:
			if e >= fn.end {
				return 0, io.ErrUnexpectedEOF
			}
			e++
			blocks = append(blocks, blockFrame{start: e, loop: op == 0x03, height: len(stack)})
		case 0x0b:
			if len(blocks) > 0 {
				blocks = blocks[:len(blocks)-1]
			}
		case 0x0c, 0x0d:
			depth, err := lunarxReadU32(code, &e, fn.end)
			if err != nil {
				return 0, err
			}
			if op == 0x0d {
				cond, ok := pop()
				if !ok {
					return 0, errors.New("wasm: stack underflow")
				}
				if cond == 0 {
					continue
				}
			}
			if int(depth) >= len(blocks) {
				if fn.results > 0 {
					v, ok := pop()
					if !ok {
						return 0, errors.New("wasm: stack underflow")
					}
					return v, nil
				}
				return 0, nil
			}
			target := len(blocks) - 1 - int(depth)
			frame := blocks[target]
			stack = stack[:frame.height]
			blocks = blocks[:target+1]
			if frame.loop {
				e = frame.start
			} else {
				blocks = blocks[:target]
				endPos, ok := fn.blockEnds[frame.start]
				if !ok {
					return 0, errors.New("wasm: missing block end")
				}
				e = endPos
			}
		case 0x20:
			idx, err := lunarxReadU32(code, &e, fn.end)
			if err != nil || int(idx) >= len(locals) {
				return 0, errors.New("wasm: bad local index")
			}
			stack = append(stack, locals[idx])
		case 0x21:
			idx, err := lunarxReadU32(code, &e, fn.end)
			if err != nil || int(idx) >= len(locals) {
				return 0, errors.New("wasm: bad local index")
			}
			v, ok := pop()
			if !ok {
				return 0, errors.New("wasm: stack underflow")
			}
			locals[idx] = v
		case 0x22:
			idx, err := lunarxReadU32(code, &e, fn.end)
			if err != nil || int(idx) >= len(locals) || len(stack) == 0 {
				return 0, errors.New("wasm: bad local.tee")
			}
			locals[idx] = stack[len(stack)-1]
		case 0x23:
			idx, err := lunarxReadU32(code, &e, fn.end)
			if err != nil || int(idx) >= len(w.globals) {
				return 0, errors.New("wasm: bad global index")
			}
			stack = append(stack, w.globals[idx])
		case 0x24:
			idx, err := lunarxReadU32(code, &e, fn.end)
			if err != nil || int(idx) >= len(w.globals) {
				return 0, errors.New("wasm: bad global index")
			}
			v, ok := pop()
			if !ok {
				return 0, errors.New("wasm: stack underflow")
			}
			w.globals[idx] = v
		case 0x2d:
			if _, err := lunarxReadU32(code, &e, fn.end); err != nil {
				return 0, err
			}
			offset, err := lunarxReadU32(code, &e, fn.end)
			if err != nil {
				return 0, err
			}
			base, ok := pop()
			if !ok {
				return 0, errors.New("wasm: stack underflow")
			}
			addr := uint64(base) + uint64(offset)
			if addr >= uint64(len(w.memory)) {
				return 0, errors.New("wasm: memory read out of bounds")
			}
			stack = append(stack, uint32(w.memory[addr]))
		case 0x3a:
			if _, err := lunarxReadU32(code, &e, fn.end); err != nil {
				return 0, err
			}
			offset, err := lunarxReadU32(code, &e, fn.end)
			if err != nil {
				return 0, err
			}
			value, ok := pop()
			if !ok {
				return 0, errors.New("wasm: stack underflow")
			}
			base, ok := pop()
			if !ok {
				return 0, errors.New("wasm: stack underflow")
			}
			addr := uint64(base) + uint64(offset)
			if addr >= uint64(len(w.memory)) {
				return 0, errors.New("wasm: memory write out of bounds")
			}
			w.memory[addr] = byte(value)
		case 0x41:
			v, err := lunarxReadS32(code, &e, fn.end)
			if err != nil {
				return 0, err
			}
			stack = append(stack, uint32(v))
		default:
			if len(stack) < 2 {
				return 0, fmt.Errorf("wasm: stack underflow at opcode 0x%02x", op)
			}
			b := stack[len(stack)-1]
			a := stack[len(stack)-2]
			stack = stack[:len(stack)-2]
			var res uint32
			switch op {
			case 0x4f: // i32.ge_u
				if a >= b {
					res = 1
				}
			case 0x6a:
				res = a + b
			case 0x6b:
				res = a - b
			case 0x6c:
				res = a * b
			case 0x71:
				res = a & b
			case 0x72:
				res = a | b
			case 0x73:
				res = a ^ b
			case 0x74:
				res = a << (b & 31)
			case 0x76:
				res = a >> (b & 31)
			default:
				return 0, fmt.Errorf("wasm: unsupported opcode 0x%02x", op)
			}
			stack = append(stack, res)
		}
	}
	if fn.results > 0 {
		if len(stack) == 0 {
			return 0, errors.New("wasm: missing result")
		}
		return stack[len(stack)-1], nil
	}
	return 0, nil
}

// lunarxFlixWasmKeys runs the embed's key-derivation module: _r fills the key
// material from the three 32-byte fragments, and _c returns the playlist key.
func lunarxFlixWasmKeys(payload []byte, seed uint32, frag1, keyFrag2, keyToken []byte) (keyMaterial, playlistKey []byte, err error) {
	w, err := lunarxParseWasm(payload)
	if err != nil {
		return nil, nil, err
	}
	n := len(frag1)
	if n == 0 || len(keyFrag2) < n || len(keyToken) < n {
		return nil, nil, errors.New("flixcloud wasm: bad key fragment lengths")
	}
	need := 1000 + 4*n
	if need > len(w.memory) {
		pages := (need + 65535) / 65536
		grown := make([]byte, pages*65536)
		copy(grown, w.memory)
		w.memory = grown
	}
	copy(w.memory[1000:1000+n], frag1[:n])
	copy(w.memory[1000+n:1000+2*n], keyFrag2[:n])
	copy(w.memory[1000+2*n:1000+3*n], keyToken[:n])
	if _, err := w.call("_s", []uint32{seed}); err != nil {
		return nil, nil, err
	}
	if _, err := w.call("_r", []uint32{1000, uint32(1000 + n), uint32(1000 + 2*n), uint32(1000 + 3*n), uint32(n)}); err != nil {
		return nil, nil, err
	}
	keyMaterial = append([]byte(nil), w.memory[1000+3*n:1000+4*n]...)
	ptr, err := w.call("_c", nil)
	if err != nil {
		return nil, nil, err
	}
	if int(ptr)+32 > len(w.memory) {
		return nil, nil, errors.New("flixcloud wasm: playlist key out of bounds")
	}
	playlistKey = append([]byte(nil), w.memory[int(ptr):int(ptr)+32]...)
	return keyMaterial, playlistKey, nil
}
