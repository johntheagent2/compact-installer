# Essential App Installer

This project helps a user reinstall their essential applications after reinstalling Windows.

## Language

**App catalog**:
The list of applications the installer offers for selection.
_Avoid_: Download list

**App selection**:
The applications the user has chosen to install from the app catalog.
_Avoid_: Download queue

**Destination disk**:
The disk the user chooses for new application installations that support a custom location. Choosing C: means using each app's default location.

**App default location**:
The installation directory chosen by an application's own installer when the user does not supply a custom destination.

**Dry run**:
Checking that every app in the app selection, and the Claude setup if Claude Code is selected, can be installed as planned without running any installer. Installation starts only after a dry run passes.
_Avoid_: Preflight, verification

**Claude Code**:
Anthropic's command-line coding assistant, offered as an app in the app catalog.
_Avoid_: Claude CLI, Claude app

**Claude setup**:
The user's personal Claude Code customizations that the installer applies after installing Claude Code: global instructions, settings, agent definitions, status line, the plugins to reinstall, and the skill catalog. It never includes sign-in credentials, account identity, history, memories, or hooks.
_Avoid_: Claude config, Claude profile, dotfiles

**Apply Claude setup**:
Putting the Claude setup into place for the current Windows user after Claude Code is installed or found already installed.
_Avoid_: Restore, sync

**Skill catalog**:
The list of skill sources the installer offers for selection when Claude Code is selected.
_Avoid_: Skill list, skills bundle

**Skill source**:
A published collection of Claude Code skills, together with the skills to take from it.
_Avoid_: Skill repo, skill package

**Setup warning**:
A problem applying part of the Claude setup that is reported in the summary without failing the run or counting as a failed app.
_Avoid_: Soft failure
