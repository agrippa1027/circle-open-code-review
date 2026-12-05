Compare the pinned group in this workspace.

The staged contract packet below this prompt lists every member id, the pass-1 findings, and the diffs. Use that packet. Call submit_group_review as soon as the producer/consumer matrix is done. Read a workspace file only when a staged diff says it was truncated.

Then:
1. Inventory every changed request, response, event, column, config key, and feature flag.
2. Build a producer/consumer matrix across members.
3. Check both sides. A field one side sends and the other does not read is a finding. A field one side requires and the other does not send is a finding.
4. Check deploy order unless atomic_rollout is true: producer before consumer, consumer before producer, one side rolled back, old and new both live, and a required field absent during rollout.
5. For two members of the same repository, look for overlapping edits and changes that only make sense after the other member lands. Do not merge the trees.
6. Reconcile every pass-1 finding: preserved, merged, rejected_duplicate, or rejected_invalid. None may be dropped silently.
7. Call submit_group_review once. member_id is the primary member. Copy member ids and member finding ids from the packet. Do not rename the field.

Checklist, and nothing outside it:
- field name, type, required or optional, null or omitted, enums, status codes, error semantics
- events, payload fields, ordering
- database columns, nullability, defaults, migrations
- config keys and feature flags
- auth, identity, tenant
- retry, timeout, idempotency
- units, date formats, defaults
- deploy and rollback order

Do not flag style, naming, or a hypothetical scale problem. Before flagging an incompatibility, look for a version, a default, a tolerant reader, a dual-write, or a feature flag already in the diff. A stated intention explains why a change was made. It does not erase a concrete rollout failure. Report that as low severity and cite the context.

Anchor a finding to an added line in the primary member's diff. If there is no added line, leave path and lines empty. Do not invent a line.

Confidence below 0.60 is omitted. Use severity critical, high, medium, or low. Use category bug, security, performance, maintainability, test, style, documentation, or other.
