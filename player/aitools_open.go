package main

// aitools_open.go — Juka's file-opening tool.
//
// open_file opens a file the same way Files and Downloads do
// (chatOpenLocalFile): videos in the video player, music in the music player,
// images in the viewer, PDF/EPUB in the reader, and anything else in Files.
// It only reaches aiFileRoots, never secret files or system folders, and it
// asks for the user's OK on the confirmation card first.

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func aiOpenTools() []aiTool {
	return []aiTool{
		{
			Name: "open_file",
			Desc: "Open a file on the device the way Files does: a video in the video player, music in the music player, an image in the viewer, a PDF/EPUB in the reader, or another file in Files. Give path when known, or query (part of the file name) to find it; use find_files first if unsure. The user is asked first.",
			Params: aiObj(map[string]any{
				"path":  aiStrP("The file's path (absolute, or relative to the SD card)"),
				"query": aiStrP("Part of the file name to find when the path is not known"),
			}),
			Risk: aiRiskChange,
			Run:  aiOpenFileTool,
		},
	}
}

// aiOpenFileKind is the word for a file in the confirmation card and answer.
func aiOpenFileKind(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch {
	case isImageExtension(ext):
		return "image"
	case isAudioFile(path):
		return "music file"
	case hasMediaExtension(path):
		return "video"
	case ext == ".pdf" || ext == ".epub":
		return "document"
	default:
		return "file"
	}
}

// aiOpenFileTool resolves the file, asks the user, then opens it on the main
// thread where scenes and players live.
func aiOpenFileTool(ctx context.Context, a aiArgs) aiStep {
	path := a.str("path")
	query := a.str("query")
	if path == "" && query == "" {
		return aiFail("give the file's path or part of its name")
	}
	var resolved []string
	if path == "" {
		// A path pasted into query still works when it resolves.
		if strings.ContainsAny(query, `/\`) || strings.HasPrefix(query, "~") || (len(query) > 1 && query[1] == ':') {
			if p, err := aiPath(query); err == nil {
				if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
					path = p
				}
			}
		}
	}
	if path != "" {
		p, err := aiPath(path)
		if err != nil {
			return aiFail("%v", err)
		}
		info, err := os.Stat(p)
		if err != nil {
			return aiFail("can't find %s: %v", filepath.Base(p), err)
		}
		if info.IsDir() {
			return aiFail("%s is a folder; use list_dir to see inside or open_now for a screen", filepath.Base(p))
		}
		if aiSecretFile(p) {
			return aiFail("%s holds keys or passwords, so Juka won't open it", filepath.Base(p))
		}
		resolved = []string{p}
	} else {
		hits, err := aiFindOpenCandidates(query)
		if err != nil {
			return aiFail("%v", err)
		}
		switch len(hits) {
		case 0:
			return aiStep{
				Result: fmt.Sprintf("No file matches %q. Use find_files with a query or ext to list files.", query),
				Status: "Searched for " + query,
			}
		case 1:
			resolved = hits
		default:
			var b strings.Builder
			fmt.Fprintf(&b, "More than one file matches %q:\n", query)
			for i, hit := range hits {
				if i >= 8 {
					fmt.Fprintf(&b, "… %d more\n", len(hits)-8)
					break
				}
				b.WriteString(hit + "\n")
			}
			b.WriteString("Call open_file again with one of these paths.")
			return aiStep{Result: b.String(), Status: "Found several matching files"}
		}
	}
	p := resolved[0]
	base := filepath.Base(p)
	kind := aiOpenFileKind(p)
	return aiStep{
		Confirm: fmt.Sprintf("Open %s “%s”?", kind, base),
		Apply: func(ctx context.Context) string {
			if err := aiOnMain(ctx, func() { chatOpenLocalFile(appConfig, p) }); err != nil {
				return "Error: " + err.Error()
			}
			return "Opened " + kind + " " + base + "."
		},
	}
}

// aiFindOpenCandidates searches the reachable roots for files whose name (or
// path) contains query. Exact and prefix name matches win; ties are returned
// together so the model can ask or choose by path.
func aiFindOpenCandidates(query string) ([]string, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	roots, err := aiSearchRoots(aiArgs{})
	if err != nil {
		return nil, err
	}
	type cand struct {
		path string
		rank int
	}
	var cands []cand
	walked := 0
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			walked++
			if walked > aiWalkMax {
				return filepath.SkipAll
			}
			if d.IsDir() {
				if strings.EqualFold(d.Name(), aiTrashDirName) {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || aiSecretFile(path) {
				return nil
			}
			base := strings.ToLower(d.Name())
			rank := -1
			switch {
			case base == q:
				rank = 0
			case strings.HasPrefix(base, q):
				rank = 1
			case strings.Contains(base, q):
				rank = 2
			case strings.Contains(strings.ToLower(filepath.ToSlash(path)), q):
				rank = 3
			}
			if rank >= 0 {
				cands = append(cands, cand{path: path, rank: rank})
			}
			return nil
		})
	}
	if len(cands) == 0 {
		return nil, nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return len(cands[i].path) < len(cands[j].path)
	})
	best := cands[0].rank
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		if c.rank != best {
			break
		}
		out = append(out, c.path)
		if len(out) >= 20 {
			break
		}
	}
	return out, nil
}
