package docs

# Every file, with its name and directory
warn contains {"rule": "FILE", "path": f.path, "line": 1, "message": sprintf("%s in %s", [f.name, f.dir])} if {
	some f in input.files
}

# An action without a README, reported at its action.yml
deny contains {"rule": "README", "path": f.path, "line": 1, "message": sprintf("%s has no README.md", [f.dir])} if {
	some f in input.files
	f.dir != "."
	not readme(f.dir)
}

readme(dir) if {
	some doc in input.documents
	some l in doc.links
	l.target == concat("/", [dir, "README.md"])
	l.kind == "file"
}
