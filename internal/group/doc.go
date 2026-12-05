// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

// Package group reviews a pinned set of repository ranges as one feature.
//
// A group is not a review. It resolves each member to immutable commits,
// checks that member out on its own, and asks the existing review pipeline to
// review that pin. Member reviews run concurrently. After every member review
// succeeds, a separate contract task compares the staged diffs. The review
// pipeline is not told about the other members and cannot read their checkouts.
package group
