package docs

# Every error is reported, one after another
warn contains {"rule": "HEADING", "path": d.path, "line": 1, "message": "never"} if {
	some d in input.documents
	d.titel == "x"
	http.send({"method": "GET", "url": "http://127.0.0.1"})
}

warn contains {"rule": "HEADING", "path": "docs/doc.md", "line": 1, "message": "never"} if to_nmber("1") == 1
