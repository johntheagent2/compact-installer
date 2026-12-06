# A single Go executable built with Charm replaces the PowerShell 5.1 scripts

The installer was written in Windows PowerShell 5.1 because it comes with Windows, so a fresh PC needs nothing else installed. In practice, its console UI was hard to build and hard to debug, and testing it with Pester, compiled fake programs and mocks was slow and fragile. We are rewriting it in Go, using the Charm libraries (Bubble Tea for every screen and live progress area, Lip Gloss for styling; Huh was considered for simple prompts, but the single-key choices fit none of its prompts). The result is one `compact-installer.exe` for windows/amd64. It still needs no runtime on a fresh Windows 11 PC. It still ships in a ZIP next to the editable `apps.json` and `claude-setup/` (these are not compiled into the exe). It keeps the same behavior and the same keys. Once the rewrite matches the current behavior, all PowerShell is removed, including the Claude setup export, which becomes a second Go program.

The deciding requirement was full control of the keys. The current flow depends on Esc to go back, A/D to select or deselect all, and single-key choices (P, I, C). Bubble Tea handles every key itself. Spectre.Console's ready-made prompts can't do this.

Screens run step by step and stay in the terminal history (not a full-screen app), so a whole run stays visible for debugging. Tests attach at three points: the whole installer run with its terminal, command runner, system facts and paths replaced; the real command runner tested against fake programs written in Go; and the export program run on its own.

## Considered Options

- **C# / .NET 10 + Spectre.Console**: .NET was already installed and the test fakes were already C#, but its prompts can't use custom keys or Esc to cancel, so the important screens would need hand-written key handling anyway. The self-contained exe is also larger.
- **Rust + ratatui**: smallest exe, but the hardest to learn and the slowest to iterate on, and more of the screen has to be built by hand.
- **Node (Ink) or Python (Textual) packed into an exe**: 50–100 MB, and packed exes often trigger antivirus false positives.
- **Keep PowerShell 5.1**: this was the problem being solved.
- **Migrate one piece at a time, with the exe calling the PowerShell modules**: at about 1,000 lines of code, the bridge would cost more than a full rewrite.

## Consequences

- Developers need the Go toolchain; end users need nothing.
- The exe is unsigned, so the user has to get past a SmartScreen warning on first run.
- Preparing WinGet still runs Windows PowerShell commands (App Installer registration, `Repair-WinGetPackageManager`), started by the exe, because those commands are only available in PowerShell.
- ADR 0001 is unchanged.
