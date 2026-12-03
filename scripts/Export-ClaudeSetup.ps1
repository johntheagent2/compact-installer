#Requires -Version 5.1
# Captures the current Claude setup into the claude-setup folder. Review the result
# with `git diff` before committing. Only an allowlist is copied; see README.md.
[CmdletBinding()]
param(
    [string]$SourceClaudeDir = (Join-Path $env:USERPROFILE '.claude'),
    [string]$SkillLockPath = (Join-Path $env:USERPROFILE '.agents\.skill-lock.json'),
    [string]$SetupDir,
    [string]$SourceProfile = $env:USERPROFILE
)
$ErrorActionPreference = 'Stop'
if (-not $SetupDir) { $SetupDir = Join-Path (Split-Path $PSScriptRoot -Parent) 'claude-setup' }
Import-Module (Join-Path $PSScriptRoot '..\src\ClaudeSetup.psm1') -Force
$written = @(Export-ClaudeSetup -SourceClaudeDir $SourceClaudeDir -SkillLockPath $SkillLockPath -SetupDir $SetupDir -SourceProfile $SourceProfile)
Write-Host ('Exported {0} files to {1}:' -f $written.Count, $SetupDir)
$written | ForEach-Object { Write-Host ('  ' + $_) }
Write-Host 'Review with: git diff -- claude-setup'
