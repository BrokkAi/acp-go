// Package v2 provides Go types for every message in the draft Agent Client
// Protocol v2 schema, generated from the official JSON Schema artifacts.
//
// ACP v2 is a parallel wire protocol, not an extension of v1 and not a
// drop-in replacement for the stable schema package. It is pinned separately
// here so breaking draft changes can be tracked explicitly without changing
// v1 callers. Do not convert messages implicitly between protocol versions:
// applications must select and negotiate one version explicitly.
//
// Regenerate this package after changing its pin:
//
//	go run ./cmd/acpgen -schema schema/v2/schema.json \
//	  -meta schema/v2/meta.json -out schema/v2 -package v2
//
// Union and enum semantics match the v1 generated package: unrecognized
// discriminators are preserved in Other variants, future enum values decode,
// and ambiguous or empty tagged unions fail to marshal.
//
// A union flattened into its parent object is generated as plain fields on
// the parent. IdleStateUpdate carries the stopReason discriminator as an
// open StopReason string (custom and future values decode unchanged, with
// their other fields, in wire order, in StopReasonFields) and the error variant's payload as
// its Error field, encoded only with StopReasonError. The state updates read
// a malformed stopReason, error, background, or _meta as not reported, as
// Rust does; elsewhere decoding is still strict (#82). Untyped "any other
// value" arms, such as ErrorData's Other, keep the raw JSON, and a decoded
// ErrorData variant re-encodes its wire value, as serde_json re-encodes a
// Value, until changed.
//
// Encoding writes what the Rust schema crate writes with serde_json: fields
// in Rust declaration order, None left out, and f64 values with a decimal
// point or exponent. See docs/schema-pin-workflow.md, Encode rules.
//
// ACP v2 patch fields distinguish an omitted property from JSON null. Those
// fields use Nullable[T], whose Set, Null, and Value members preserve all
// three wire states: omitted, explicit null, and a concrete value. Other
// optional fields are Nullable too, but there Rust reads null as None, so a
// null is encoded as an omitted field.
//
// The upsert updates (ToolCallUpdate, TerminalUpdate, UserMessage,
// AgentMessage, AgentThought, SessionInfoUpdate, UsageUpdate,
// CompactionUpdate, SubagentUpdate, and SessionMessage) have an ApplyUpdate
// method that applies a later update to stored entity state,
// as Rust's apply_update does. Their top-level _meta is a metadata patch,
// applied by ApplyMetaUpdate: an object patches the stored metadata by
// top-level key instead of replacing it. This differs from v1, where a _meta
// object replaces the stored metadata as a whole, and from every other v2
// _meta, which describes only the object carrying it.
//
// The maps the Rust schema crate holds as an IndexMap (schema crate 1.20) are
// a jsonvalue.IndexMap, which keeps the order of the wire: an elicitation
// form's Properties and its accepted Content, and the other fields of a
// custom stop reason (StopReasonFields). The other members of an unknown
// union variant are written back in wire order too.
//
// Integer formats retain their JSON Schema wire width; ProtocolVersion is a
// uint16 and ErrorCode is an int32.
//
// This package is the stable draft surface only. ACP v2's optional
// ("unstable") features live in the opt-in schema/v2/unstable package and are
// not re-exported here.
package v2
