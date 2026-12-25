package docs

# The questions are evaluated without the print calls, so an error in one
# stops only the check
questions contains {"id": "q", "path": d.path, "line": 1, "blocks": d.blocks, "ask": "Is it short?"} if {
	some d in input.documents
	print(to_number("x"))
}
