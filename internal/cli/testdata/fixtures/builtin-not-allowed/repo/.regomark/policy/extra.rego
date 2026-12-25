package docs

# A policy gets no built-in function that reaches the network
deny contains {"rule": "HEADING", "path": "docs/doc.md", "line": 1, "message": "never"} if {
	http.send({"method": "GET", "url": "http://127.0.0.1:1/"}).status_code == 200
}
