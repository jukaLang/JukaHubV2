package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	dir := "player"
	declared := map[string]bool{}
	funcRe := regexp.MustCompile(`(?m)^func\s+(?:\([^)]*\)\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	methodRe := regexp.MustCompile(`(?m)^func\s*\(([^)]*)\)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.Contains(p, "vendor") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		src := string(data)
		for _, m := range funcRe.FindAllStringSubmatch(src, -1) {
			declared[m[1]] = true
		}
		for _, m := range methodRe.FindAllStringSubmatch(src, -1) {
			declared[m[2]] = true
		}
		return nil
	})
	builtins := map[string]bool{"if": true, "for": true, "range": true, "switch": true, "func": true, "go": true, "defer": true, "select": true, "map": true, "chan": true, "new": true, "len": true, "cap": true, "make": true, "append": true, "copy": true, "delete": true, "panic": true, "recover": true, "int": true, "int8": true, "int16": true, "int32": true, "int64": true, "uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "byte": true, "rune": true, "string": true, "float32": true, "float64": true, "bool": true, "error": true, "any": true, "iota": true, "nil": true, "true": true, "false": true}
	callRe := regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	testFiles := []string{"ports_libs_test.go", "webpage_captcha_load_test.go", "webpage_captcha_test.go", "hakux_handoff_test.go", "oldbits_handoff_test.go", "portreclaim_test.go", "browser_engines_wall_test.go"}
	for _, tf := range testFiles {
		data, err := os.ReadFile(filepath.Join(dir, tf))
		if err != nil {
			fmt.Println("ERR", tf, err)
			continue
		}
		src := string(data)
		seen := map[string]bool{}
		for _, m := range callRe.FindAllStringSubmatch(src, -1) {
			n := m[1]
			if declared[n] || builtins[n] || seen[n] {
				continue
			}
			seen[n] = true
			fmt.Println(tf + ": " + n)
		}
	}
}
