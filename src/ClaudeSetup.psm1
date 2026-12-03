#Requires -Version 5.1
Set-StrictMode -Version Latest

# The Claude setup is an allowlisted snapshot (see docs/adr/0001). Only these
# paths, relative to the Claude folder, are ever exported or applied.
$script:SetupFiles = @('CLAUDE.md', 'settings.json', 'statusline.js')
$script:SetupAgentFolder = 'agents'
$script:ProfileTokens = [ordered]@{
    Escaped = '{{USERPROFILE_ESCAPED}}'
    Forward = '{{USERPROFILE_FORWARD}}'
    Plain   = '{{USERPROFILE}}'
}
$script:CredentialPatterns = [ordered]@{
    'Anthropic or OpenAI API key'  = 'sk-(?:ant-)?[A-Za-z0-9_-]{20,}'
    'GitHub token'                 = '(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})'
    'Slack token'                  = 'xox[abeprs]-[A-Za-z0-9-]{10,}'
    'AWS access key'               = '\b(?:AKIA|ASIA)[0-9A-Z]{16}\b'
    'Google API key'               = 'AIza[0-9A-Za-z_-]{30,}'
    'JSON web token'               = 'eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}'
    'Bearer token'                 = '(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{20,}'
    'private key'                  = '-----BEGIN [A-Z ]*PRIVATE KEY-----'
    'sign-in data'                 = '(?i)"(?:oauthAccount|claudeAiOauth|accessToken|refreshToken|idToken|emailAddress)"\s*:'
    'secret value'                 = '(?i)"[A-Za-z0-9_.-]*(?:api[_-]?key|token|secret|password|passwd|credential|authorization)[A-Za-z0-9_.-]*"\s*:\s*"[^"]{6,}"'
}

function Read-JsonFile {
    param([string]$Path, [string]$Label)
    try { Get-Content -LiteralPath $Path -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json -ErrorAction Stop }
    catch { throw ("Cannot read ${Label}: " + $_.Exception.Message) }
}

function Test-NonEmptyString {
    param($Object, [string]$Field)
    $Object.PSObject.Properties[$Field] -and $Object.$Field -is [string] -and -not [string]::IsNullOrWhiteSpace($Object.$Field)
}

function Test-SkillSourceText {
    param([string]$Text)
    $Text -match '^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$' -or $Text -match '^https://[^\s"<>]+$'
}

function Read-SkillCatalog {
    param([string]$Path)
    $name = 'skills.json'
    $document = Read-JsonFile $Path $name
    if (-not $document -or -not $document.PSObject.Properties['schemaVersion'] -or $document.schemaVersion -isnot [int] -or $document.schemaVersion -ne 1) { throw "${name}: schemaVersion must be 1." }
    if (-not $document.PSObject.Properties['sources'] -or $document.sources -isnot [array] -or $document.sources.Count -eq 0) { throw "${name}: sources must be a nonempty array." }
    $seenSources = @{}
    $result = @()
    foreach ($entry in $document.sources) {
        if ($null -eq $entry) { throw "${name}: source entry cannot be null." }
        if (-not (Test-NonEmptyString $entry 'source') -or -not (Test-SkillSourceText $entry.source)) { throw "${name}: source must be a GitHub owner/repo or an https URL." }
        $source = $entry.source
        if ($seenSources.ContainsKey($source)) { throw "${name}: duplicate source '$source'." }
        $seenSources[$source] = $true
        if (-not $entry.PSObject.Properties['skills'] -or $entry.skills -isnot [array] -or $entry.skills.Count -eq 0) { throw "${name}: '$source' skills must be a nonempty array." }
        $seenSkills = @{}
        $skills = @()
        foreach ($skill in $entry.skills) {
            if ($null -eq $skill) { throw "${name}: skill entry in '$source' cannot be null." }
            if (-not (Test-NonEmptyString $skill 'name') -or $skill.name -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]*$') { throw "${name}: '$source' has a skill with an invalid name." }
            if ($seenSkills.ContainsKey($skill.name)) { throw "${name}: duplicate skill '$($skill.name)' in '$source'." }
            $seenSkills[$skill.name] = $true
            if (-not (Test-NonEmptyString $skill 'description')) { throw "${name}: '$($skill.name)' description must be a nonempty string." }
            if (-not $skill.PSObject.Properties['selected'] -or $skill.selected -isnot [bool]) { throw "${name}: '$($skill.name)' selected must be true or false." }
            $skills += [pscustomobject]@{ Name = $skill.name; Description = $skill.description; Selected = $skill.selected }
        }
        $result += [pscustomobject]@{ Source = $source; Skills = $skills }
    }
    $result
}

function Read-PluginList {
    param([string]$Path)
    $name = 'plugins.json'
    $document = Read-JsonFile $Path $name
    if (-not $document -or -not $document.PSObject.Properties['schemaVersion'] -or $document.schemaVersion -isnot [int] -or $document.schemaVersion -ne 1) { throw "${name}: schemaVersion must be 1." }
    if (-not $document.PSObject.Properties['marketplaces'] -or $document.marketplaces -isnot [array]) { throw "${name}: marketplaces must be an array." }
    $result = @()
    foreach ($marketplace in $document.marketplaces) {
        if ($null -eq $marketplace -or -not (Test-NonEmptyString $marketplace 'name') -or -not (Test-NonEmptyString $marketplace 'source') -or -not (Test-SkillSourceText $marketplace.source)) { throw "${name}: each marketplace needs a name and a GitHub owner/repo or https URL source." }
        if (-not $marketplace.PSObject.Properties['plugins'] -or $marketplace.plugins -isnot [array]) { throw "${name}: '$($marketplace.name)' plugins must be an array." }
        foreach ($plugin in $marketplace.plugins) {
            if ($plugin -isnot [string] -or $plugin -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]*$') { throw "${name}: '$($marketplace.name)' has an invalid plugin name." }
            $result += [pscustomobject]@{ Marketplace = $marketplace.name; Source = $marketplace.source; Name = $plugin }
        }
    }
    , $result
}

function Get-SetupFileList {
    param([string]$SetupDir)
    $files = @()
    foreach ($name in $script:SetupFiles) {
        if (Test-Path -LiteralPath (Join-Path $SetupDir $name) -PathType Leaf) { $files += $name }
    }
    $agents = Join-Path $SetupDir $script:SetupAgentFolder
    if (Test-Path -LiteralPath $agents -PathType Container) {
        foreach ($file in Get-ChildItem -LiteralPath $agents -File -Filter *.md | Sort-Object Name) { $files += ($script:SetupAgentFolder + '\' + $file.Name) }
    }
    , $files
}

function Get-ClaudeSetupPlan {
    param(
        [Parameter(Mandatory)][string]$SetupDir,
        [Parameter(Mandatory)][string]$ClaudeDir,
        [object[]]$Catalog
    )
    if (-not (Test-Path -LiteralPath $SetupDir -PathType Container)) { throw ('Claude setup folder not found: ' + $SetupDir) }
    $relative = Get-SetupFileList $SetupDir
    if ($relative.Count -eq 0) { throw ('Claude setup folder contains no setup files: ' + $SetupDir) }
    $pluginPath = Join-Path $SetupDir 'plugins.json'
    $skillPath = Join-Path $SetupDir 'skills.json'
    if (-not (Test-Path -LiteralPath $pluginPath -PathType Leaf)) { throw 'Claude setup is missing plugins.json.' }
    $plugins = Read-PluginList $pluginPath
    $settingsPath = Join-Path $SetupDir 'settings.json'
    if (Test-Path -LiteralPath $settingsPath -PathType Leaf) { [void](Read-JsonFile $settingsPath 'settings.json') }
    if (-not $Catalog) { $Catalog = @(Read-SkillCatalog $skillPath) }
    $files = @()
    foreach ($item in $relative) {
        $target = Join-Path $ClaudeDir $item
        $files += [pscustomobject]@{ Path = $item; Target = $target; Exists = (Test-Path -LiteralPath $target -PathType Leaf) }
    }
    $skills = @()
    foreach ($group in $Catalog) {
        $names = @($group.Skills | Where-Object Selected | ForEach-Object Name)
        if ($names.Count -gt 0) { $skills += [pscustomobject]@{ Source = $group.Source; Names = $names } }
    }
    [pscustomobject]@{
        Files   = $files
        Backups = @($files | Where-Object Exists | ForEach-Object Path)
        Plugins = @($plugins)
        Skills  = $skills
    }
}

function Update-ProcessPath {
    $machine = [Environment]::GetEnvironmentVariable('Path', 'Machine')
    $user = [Environment]::GetEnvironmentVariable('Path', 'User')
    $env:Path = (@($machine, $user, $env:Path) | Where-Object { $_ }) -join ';'
}

function Resolve-ClaudeSetupTools {
    Update-ProcessPath
    $claude = Get-Command 'claude' -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    $npx = Get-Command 'npx.cmd', 'npx' -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    [pscustomobject]@{
        Claude = $(if ($claude) { $claude.Source } else { $null })
        Npx    = $(if ($npx) { $npx.Source } else { $null })
    }
}

function Invoke-SetupTool {
    param([string]$Path, [string[]]$Arguments, [hashtable]$Environment = @{})
    $previous = @{}
    $previousPreference = $ErrorActionPreference
    foreach ($key in $Environment.Keys) {
        $previous[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        [Environment]::SetEnvironmentVariable($key, $Environment[$key], 'Process')
    }
    try {
        $ErrorActionPreference = 'Continue'
        $global:LASTEXITCODE = $null
        $lines = @(& $Path @Arguments 2>&1 | ForEach-Object { ([string]$_) -replace '\x1B\[[0-?]*[ -/]*[@-~]', '' })
        $code = if ($null -eq $global:LASTEXITCODE) { -1 } else { [int]$global:LASTEXITCODE }
        [pscustomobject]@{ Code = $code; Output = ($lines -join [Environment]::NewLine).Trim() }
    }
    catch { [pscustomobject]@{ Code = -1; Output = $_.Exception.Message } }
    finally {
        $ErrorActionPreference = $previousPreference
        foreach ($key in $Environment.Keys) { [Environment]::SetEnvironmentVariable($key, $previous[$key], 'Process') }
    }
}

function New-SetupWarning {
    param([string]$Message, [string]$Detail = '')
    [pscustomobject]@{ Message = $Message; Detail = $Detail }
}

function Expand-ProfileTokens {
    param([string]$Text, [string]$Profile)
    $Text = $Text.Replace($script:ProfileTokens.Escaped, $Profile.Replace('\', '\\'))
    $Text = $Text.Replace($script:ProfileTokens.Forward, $Profile.Replace('\', '/'))
    $Text.Replace($script:ProfileTokens.Plain, $Profile)
}

function Convert-ProfileToTokens {
    param([string]$Text, [string]$Profile)
    $forms = @(
        @($Profile.Replace('\', '\\'), $script:ProfileTokens.Escaped),
        @($Profile.Replace('\', '/'), $script:ProfileTokens.Forward),
        @($Profile, $script:ProfileTokens.Plain)
    )
    foreach ($form in $forms) {
        $token = $form[1]
        $Text = [regex]::Replace($Text, [regex]::Escape($form[0]), [System.Text.RegularExpressions.MatchEvaluator]{ $token }, 'IgnoreCase')
    }
    $Text
}

function Invoke-ClaudeSetupApply {
    param(
        [Parameter(Mandatory)][string]$SetupDir,
        [Parameter(Mandatory)][string]$TargetProfile,
        [object[]]$Catalog,
        [string]$ClaudePath,
        [string]$NpxPath
    )
    $claudeDir = Join-Path $TargetProfile '.claude'
    $plan = Get-ClaudeSetupPlan -SetupDir $SetupDir -ClaudeDir $claudeDir -Catalog @($Catalog | Where-Object { $_ })
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    $backupRoot = Join-Path $claudeDir ('backups\compact-installer-' + (Get-Date -Format 'yyyyMMdd-HHmmss-fff'))
    foreach ($file in $plan.Files) {
        if ($file.Exists) {
            $backup = Join-Path $backupRoot $file.Path
            [void][IO.Directory]::CreateDirectory((Split-Path $backup -Parent))
            Copy-Item -LiteralPath $file.Target -Destination $backup -Force -ErrorAction Stop
        }
    }
    foreach ($file in $plan.Files) {
        $text = [IO.File]::ReadAllText((Join-Path $SetupDir $file.Path), $utf8)
        [void][IO.Directory]::CreateDirectory((Split-Path $file.Target -Parent))
        [IO.File]::WriteAllText($file.Target, (Expand-ProfileTokens $text $TargetProfile), $utf8)
    }

    $warnings = @()
    $addedMarketplaces = @{}
    foreach ($plugin in $plan.Plugins) {
        if (-not $ClaudePath) { $warnings += New-SetupWarning ('Plugin ' + $plugin.Name + ' not installed: claude was not found.'); continue }
        if (-not $addedMarketplaces.ContainsKey($plugin.Source)) {
            $add = Invoke-SetupTool $ClaudePath @('plugin', 'marketplace', 'add', $plugin.Source)
            $addedMarketplaces[$plugin.Source] = ($add.Code -eq 0)
            if ($add.Code -ne 0) { $warnings += New-SetupWarning ('Plugin marketplace ' + $plugin.Source + ' could not be added (exit ' + $add.Code + ').') $add.Output }
        }
        if (-not $addedMarketplaces[$plugin.Source]) { continue }
        $install = Invoke-SetupTool $ClaudePath @('plugin', 'install', $plugin.Name)
        if ($install.Code -ne 0) { $warnings += New-SetupWarning ('Plugin ' + $plugin.Name + ' could not be installed (exit ' + $install.Code + ').') $install.Output }
    }
    $telemetryOff = @{ DO_NOT_TRACK = '1'; DISABLE_TELEMETRY = '1' }
    foreach ($group in $plan.Skills) {
        if (-not $NpxPath) { $warnings += New-SetupWarning ('Skills from ' + $group.Source + ' not installed: npx was not found.'); continue }
        $arguments = @('-y', 'skills', 'add', $group.Source, '-g', '-a', 'claude-code', '-s') + $group.Names + @('-y')
        $run = Invoke-SetupTool $NpxPath $arguments $telemetryOff
        if ($run.Code -ne 0) { $warnings += New-SetupWarning ('Skills from ' + $group.Source + ' could not be installed (exit ' + $run.Code + ').') $run.Output }
    }
    $warnings
}

function Test-CredentialContent {
    param([string]$Text)
    foreach ($entry in $script:CredentialPatterns.GetEnumerator()) {
        if ($Text -match $entry.Value) { return $entry.Key }
    }
    return $null
}

function Get-SkillDescription {
    param([string[]]$Candidates, [string]$Fallback)
    foreach ($path in $Candidates) {
        if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { continue }
        $lines = @(Get-Content -LiteralPath $path -Encoding UTF8 -TotalCount 40)
        if ($lines.Count -lt 2 -or $lines[0].Trim() -ne '---') { continue }
        for ($i = 1; $i -lt $lines.Count -and $lines[$i].Trim() -ne '---'; $i++) {
            if ($lines[$i] -notmatch '^description:\s*(.*)$') { continue }
            $value = $Matches[1].Trim()
            if ($value -match '^[>|][+-]?$') {
                $parts = @()
                for ($j = $i + 1; $j -lt $lines.Count -and $lines[$j] -match '^\s+\S'; $j++) { $parts += $lines[$j].Trim() }
                $value = $parts -join ' '
            }
            if ($value.Length -ge 2 -and (($value[0] -eq '"' -and $value[-1] -eq '"') -or ($value[0] -eq "'" -and $value[-1] -eq "'"))) { $value = $value.Substring(1, $value.Length - 2) }
            if ($value) {
                if ($value.Length -gt 240) { $value = $value.Substring(0, 237) + '...' }
                return $value
            }
        }
    }
    return $Fallback
}

function Export-ClaudeSetup {
    param(
        [Parameter(Mandatory)][string]$SourceClaudeDir,
        [Parameter(Mandatory)][string]$SkillLockPath,
        [Parameter(Mandatory)][string]$SetupDir,
        [Parameter(Mandatory)][string]$SourceProfile
    )
    if (-not (Test-Path -LiteralPath $SourceClaudeDir -PathType Container)) { throw ('Claude folder not found: ' + $SourceClaudeDir) }
    $utf8 = New-Object System.Text.UTF8Encoding($false)
    $sourceRoot = $SourceProfile.TrimEnd('\', '/')
    $output = [ordered]@{}
    $settings = $null
    foreach ($relative in (Get-SetupFileList $SourceClaudeDir)) {
        $text = [IO.File]::ReadAllText((Join-Path $SourceClaudeDir $relative), $utf8)
        if ($relative -eq 'settings.json') {
            $settings = try { $text | ConvertFrom-Json -ErrorAction Stop } catch { throw ('Cannot read settings.json: ' + $_.Exception.Message) }
            if ($settings.PSObject.Properties['hooks']) { $settings.PSObject.Properties.Remove('hooks') }
            $text = ($settings | ConvertTo-Json -Depth 32) -replace '\\u0027', "'" -replace '\\u003c', '<' -replace '\\u003e', '>' -replace '\\u0026', '&'
        }
        $output[$relative] = Convert-ProfileToTokens $text $sourceRoot
    }

    # Plugin list: enabled plugins grouped by marketplace, with the marketplace source.
    $marketplaces = @()
    if ($settings -and $settings.PSObject.Properties['enabledPlugins']) {
        $known = $null
        $knownPath = Join-Path $SourceClaudeDir 'plugins\known_marketplaces.json'
        if (Test-Path -LiteralPath $knownPath -PathType Leaf) { $known = Read-JsonFile $knownPath 'known_marketplaces.json' }
        $groups = [ordered]@{}
        foreach ($entry in $settings.enabledPlugins.PSObject.Properties) {
            if ($entry.Value -ne $true) { continue }
            if ($entry.Name -notmatch '^([^@]+)@([^@]+)$') { throw ("Cannot export plugin '" + $entry.Name + "': expected name@marketplace.") }
            if (-not $groups.Contains($Matches[2])) { $groups[$Matches[2]] = @() }
            $groups[$Matches[2]] += $Matches[1]
        }
        foreach ($marketplace in $groups.Keys) {
            $info = if ($known -and $known.PSObject.Properties[$marketplace]) { $known.$marketplace.source } else { $null }
            $source = $null
            if ($info) {
                if ($info.PSObject.Properties['repo']) { $source = $info.repo }
                elseif ($info.PSObject.Properties['url']) { $source = $info.url }
            }
            if (-not $source) { throw ("Cannot export plugins: marketplace '$marketplace' is not in known_marketplaces.json.") }
            $marketplaces += [ordered]@{ name = $marketplace; source = $source; plugins = @($groups[$marketplace]) }
        }
    }
    $output['plugins.json'] = ([ordered]@{ schemaVersion = 1; marketplaces = $marketplaces } | ConvertTo-Json -Depth 8)

    # Skill catalog from the skills installer's lock file. Account-synced skills are not in it.
    $lock = Read-JsonFile $SkillLockPath 'the skills lock file'
    $sourceOrder = @()
    $bySource = @{}
    $syncedDir = Join-Path $SourceClaudeDir 'skills\synced'
    $lockDir = Split-Path $SkillLockPath -Parent
    if ($lock.PSObject.Properties['skills']) {
        foreach ($entry in $lock.skills.PSObject.Properties) {
            if (Test-Path -LiteralPath (Join-Path $syncedDir $entry.Name)) { continue }
            $source = $entry.Value.source
            if (-not $bySource.ContainsKey($source)) { $bySource[$source] = @(); $sourceOrder += $source }
            $description = Get-SkillDescription @((Join-Path $SourceClaudeDir ('skills\' + $entry.Name + '\SKILL.md')), (Join-Path $lockDir ('skills\' + $entry.Name + '\SKILL.md'))) ('Skill from ' + $source)
            $bySource[$source] += [ordered]@{ name = $entry.Name; description = $description; selected = $true }
        }
    }
    $sources = @(foreach ($source in $sourceOrder) { [ordered]@{ source = $source; skills = @($bySource[$source]) } })
    $output['skills.json'] = ([ordered]@{ schemaVersion = 1; sources = $sources } | ConvertTo-Json -Depth 8)
    $output['skills.json'] = Convert-ProfileToTokens $output['skills.json'] $sourceRoot

    # Refuse to write anything that looks like a credential. Nothing is written before this passes.
    foreach ($relative in $output.Keys) {
        $finding = Test-CredentialContent $output[$relative]
        if ($finding) { throw ("Export refused: $relative contains something that looks like a credential ($finding). Nothing was written.") }
    }

    [void][IO.Directory]::CreateDirectory($SetupDir)
    $agentsOut = Join-Path $SetupDir $script:SetupAgentFolder
    if (Test-Path -LiteralPath $agentsOut) { Remove-Item -LiteralPath $agentsOut -Recurse -Force }
    foreach ($name in ($script:SetupFiles + @('plugins.json', 'skills.json'))) {
        $stale = Join-Path $SetupDir $name
        if (Test-Path -LiteralPath $stale) { Remove-Item -LiteralPath $stale -Force }
    }
    foreach ($relative in $output.Keys) {
        $path = Join-Path $SetupDir $relative
        [void][IO.Directory]::CreateDirectory((Split-Path $path -Parent))
        [IO.File]::WriteAllText($path, $output[$relative], $utf8)
    }
    $output.Keys
}

Export-ModuleMember -Function Export-ClaudeSetup, Read-SkillCatalog, Get-ClaudeSetupPlan, Invoke-ClaudeSetupApply, Resolve-ClaudeSetupTools
