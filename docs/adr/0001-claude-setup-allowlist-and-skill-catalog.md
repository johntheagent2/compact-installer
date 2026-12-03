# Claude setup is an allowlisted, committed snapshot; skills come from a skill catalog

The installer restores the user's Claude setup after installing Claude Code without ever carrying sign-in credentials or account identity. The setup is therefore built by an export script from an explicit allowlist (global instructions, settings, agent definitions, status line, plugin names, skill catalog) rather than by copying the Claude folder minus known secrets, so files a future Claude Code version adds stay excluded by default. Its content was judged non-sensitive, so it is committed to the public repo like the app catalog; the export refuses to write anything that looks like a credential, so a token later added to settings cannot be published by accident.

Skills are not copied as files. They are recorded as skill sources in a skill catalog and installed on the new PC by the `skills` installer (`npx skills`), one source after another, with telemetry disabled. This keeps the skills updatable with `npx skills update` and lets the user pick skills with checkboxes, at the cost of requiring Node.js and network access during installation.

## Considered Options

- **Copy everything except known secrets**: rejected; a secret file added by a future Claude Code version would leak silently.
- **Snapshot kept out of git, bundled only into the ZIP**: unnecessary once the content was judged non-sensitive.
- **Copy skill folders as files**: rejected; loses update tracking and the per-skill selection the user wanted.
- **Interactive `npx skills` picker during installation**: rejected; it would stall an otherwise unattended installation.
