package docs

# The $ref of a schema can name a file outside the repository
# METADATA
# title: Never
# schemas:
#   - input: {"$ref": "file:///no/such/file"}
deny contains {"rule": "HEADING", "path": "docs/doc.md", "line": 1, "message": rego.metadata.rule().title} if false
