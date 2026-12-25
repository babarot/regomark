package policy

import (
	"slices"

	"github.com/open-policy-agent/opa/v1/ast"
)

// allowedBuiltins are the OPA built-in functions policies may call: those
// that compute a value from their arguments, the clock or a random source.
// The policies come with the repository being checked, which may be somebody
// else's, so they must not reach the network, the files or the environment
// of whoever runs regomark.
//
// It lists what is allowed, so that a function a later OPA adds stays out
// until it is looked at. Left out on purpose:
//
//   - http.send and net.lookup_ip_addr, which reach the network;
//   - json.match_schema and json.verify_schema, which fetch what a $ref in
//     the schema names, over HTTP or from a file. AllowNet does not stop the
//     files;
//   - opa.runtime, which is there to show the configuration and the
//     environment of OPA.
var allowedBuiltins = []string{
	// Operators, and what the compiler rewrites other syntax into
	"and", "assign", "div", "eq", "equal", "gt", "gte", "internal.member_2",
	"internal.member_3", "internal.print", "internal.template_string", "lt",
	"lte", "minus", "mul", "neq", "or", "plus", "print",
	"rem",
	// Numbers and bits
	"abs", "bits.and", "bits.lsh", "bits.negate", "bits.or", "bits.rsh",
	"bits.xor", "ceil", "floor", "format_int", "numbers.range",
	"numbers.range_step", "rand.intn", "round", "to_number", "units.parse",
	"units.parse_bytes",
	// Aggregates
	"all", "any", "count", "max", "min", "product", "sort", "sum",
	// Strings
	"concat", "contains", "endswith", "indexof", "indexof_n", "lower",
	"replace", "split", "sprintf", "startswith", "strings.any_prefix_match",
	"strings.any_suffix_match", "strings.count", "strings.render_template",
	"strings.replace_n", "strings.reverse", "strings.split_n", "substring",
	"trim", "trim_left", "trim_prefix", "trim_right", "trim_space",
	"trim_suffix", "upper",
	// Patterns
	"glob.match", "glob.quote_meta", "re_match",
	"regex.find_all_string_submatch_n", "regex.find_n", "regex.globs_match",
	"regex.is_valid", "regex.match", "regex.replace", "regex.split",
	"regex.template_match",
	// Arrays, sets, objects and graphs
	"array.concat", "array.flatten", "array.reverse", "array.slice",
	"graph.reachable", "graph.reachable_paths", "intersection",
	"object.filter", "object.get", "object.keys", "object.remove",
	"object.subset", "object.union", "object.union_n", "set_diff", "union",
	"walk",
	// Types
	"cast_array", "cast_boolean", "cast_null", "cast_object", "cast_set",
	"cast_string", "is_array", "is_boolean", "is_null", "is_number",
	"is_object", "is_set", "is_string", "type_name",
	// Encodings
	"base64.decode", "base64.encode", "base64.is_valid", "base64url.decode",
	"base64url.encode", "base64url.encode_no_pad", "hex.decode", "hex.encode",
	"json.filter", "json.is_valid", "json.marshal",
	"json.marshal_with_options", "json.patch", "json.pointer_escape",
	"json.remove", "json.unmarshal", "uri.is_valid", "uri.parse",
	"urlquery.decode", "urlquery.decode_object", "urlquery.encode",
	"urlquery.encode_object", "yaml.is_valid", "yaml.marshal",
	"yaml.unmarshal",
	// Hashes, versions, identifiers and addresses
	"crypto.hmac.equal", "crypto.hmac.md5", "crypto.hmac.sha1",
	"crypto.hmac.sha256", "crypto.hmac.sha512", "crypto.md5", "crypto.sha1",
	"crypto.sha256", "net.cidr_contains", "net.cidr_contains_matches",
	"net.cidr_expand", "net.cidr_intersects", "net.cidr_is_valid",
	"net.cidr_merge", "net.cidr_overlap", "semver.compare",
	"semver.is_valid", "uuid.parse", "uuid.rfc4122",
	// Certificates, tokens and signatures, from keys given as arguments
	"crypto.parse_private_keys", "crypto.x509.parse_and_verify_certificates",
	"crypto.x509.parse_and_verify_certificates_with_options",
	"crypto.x509.parse_certificate_request", "crypto.x509.parse_certificates",
	"crypto.x509.parse_keypair", "crypto.x509.parse_rsa_private_key",
	"io.jwt.decode", "io.jwt.decode_verify", "io.jwt.encode_sign",
	"io.jwt.encode_sign_raw", "io.jwt.verify_eddsa", "io.jwt.verify_es256",
	"io.jwt.verify_es384", "io.jwt.verify_es512", "io.jwt.verify_hs256",
	"io.jwt.verify_hs384", "io.jwt.verify_hs512", "io.jwt.verify_ps256",
	"io.jwt.verify_ps384", "io.jwt.verify_ps512", "io.jwt.verify_rs256",
	"io.jwt.verify_rs384", "io.jwt.verify_rs512", "providers.aws.sign_req",
	// GraphQL documents
	"graphql.is_valid", "graphql.parse", "graphql.parse_and_verify",
	"graphql.parse_query", "graphql.parse_schema", "graphql.schema_is_valid",
	// Time
	"time.add_date", "time.clock", "time.date", "time.diff", "time.format",
	"time.now_ns", "time.parse_duration_ns", "time.parse_ns",
	"time.parse_rfc3339_ns", "time.weekday",
	// Rego itself
	"rego.metadata.chain", "rego.metadata.rule", "rego.parse_module", "trace",
}

// capabilities returns what the policies are compiled and evaluated with.
// Every compiler and evaluation of a policy must use it.
func capabilities() *ast.Capabilities {
	c := ast.CapabilitiesForThisVersion()
	c.Builtins = slices.DeleteFunc(slices.Clone(c.Builtins), func(b *ast.Builtin) bool {
		return !slices.Contains(allowedBuiltins, b.Name)
	})
	// Not nil, which would allow every host. It stops only the hosts: a
	// file:// $ref in a schemas annotation would still be opened, so Load
	// refuses those annotations
	c.AllowNet = []string{}
	return c
}
