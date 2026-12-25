package docs

deny contains {"rule": "HEADING", "path": doc.path, "line": 1, "message": "the file name must be lower case"} if {
	some doc in input.documents
	doc.name != lower(doc.name)
}

# dney for deny
dney contains {"rule": "HEADING", "path": doc.path, "line": 1, "message": "a document must start with a heading"} if {
	some doc in input.documents
	doc.blocks[0].kind != "heading"
}
