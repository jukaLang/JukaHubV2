package main

// epubreader_alias.go — convenience entry points for the EPUB reader, which
// is the same reader that opens PDFs (pdfreader.go).

func openEpubReader(config *Config, path string) bool {
	return pdfvOpenDocument(config, path)
}

func openEPUBReader(config *Config, path string) bool {
	return pdfvOpenDocument(config, path)
}

func openEpub(config *Config, path string) bool {
	return pdfvOpenDocument(config, path)
}