package main

import (
	"testing"
	"time"
)

func TestSiteAppsProbeTmp(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	InitLogging()
	browserJavaScriptOff.Store(false)
	for _, target := range []string{"https://www.instagram.com/", "https://www.instagram.com/accounts/login/", "https://m.facebook.com/"} {
		t0 := time.Now()
		page := browseWebPageResult(browserNavigation{URL: target}, webJSLoadGeneration())
		t.Logf("== %s final=%s fail=%v took=%v links=%d", target, page.FinalURL, page.Fail != nil, time.Since(t0).Round(time.Millisecond), len(page.Links))
		for i, link := range page.Links {
			if i >= 20 {
				break
			}
			t.Logf("link[%d] text=%q href=%q", i, link.Text, link.URL)
		}
		if page.Doc != nil {
			seen := map[*webControl]bool{}
			for _, block := range page.Doc.Blocks {
				for _, run := range block.Runs {
					c := run.Style.Control
					if c == nil || seen[c] {
						continue
					}
					seen[c] = true
					t.Logf("control kind=%q name=%q label=%q placeholder=%q secret=%v formID=%d action=%q method=%q", c.Kind, c.Name, c.Label, c.Placeholder, c.Secret, c.Form.ID, c.Form.Action, c.Form.Method)
				}
			}
		}
	}
}
