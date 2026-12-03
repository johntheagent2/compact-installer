# Implementer subagent

- Whenever a skill calls for an *implementer subagent*, spawn it with `subagent_type: "implementer"` (Sonnet, medium effort). Pass context pointers (spec, ticket, notes, commits), not copies.
- Under `/implement`, hand the coding to one `implementer` working in place in the main checkout. You keep the commit and the `code-review` steps.
- When an implementer reports success, treat its report as a claim: read the diff, check every acceptance criterion, and re-run the verification commands yourself before `code-review`.
- When an implementer reports failing checks or blockers, summarize them for the user and ask how to proceed (answer the questions, amend the spec and re-run, or fix directly). Under `/implement-spec`, hold that ticket and the tickets that depend on it; keep the rest of the frontier running.
