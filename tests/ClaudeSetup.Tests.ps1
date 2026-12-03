$root = Split-Path $PSScriptRoot -Parent
Import-Module (Join-Path $root 'src\ClaudeSetup.psm1') -Force

function New-TestFile {
    param([string]$Path, [string]$Content)
    [void][IO.Directory]::CreateDirectory((Split-Path $Path -Parent))
    [IO.File]::WriteAllText($Path, $Content, (New-Object System.Text.UTF8Encoding($false)))
}
function Get-TestTree {
    param([string]$Path)
    @(Get-ChildItem -LiteralPath $Path -Recurse -File | ForEach-Object { $_.FullName.Substring($Path.Length + 1) } | Sort-Object)
}

Describe 'Exporting the Claude setup' {
    BeforeEach {
        $profile = Join-Path $TestDrive 'Users\olduser'
        $claude = Join-Path $profile '.claude'
        $lock = Join-Path $profile '.agents\.skill-lock.json'
        $setup = Join-Path $TestDrive ('setup-' + [guid]::NewGuid().ToString('N'))
        $escaped = $profile.Replace('\', '\\')
        $forward = $profile.Replace('\', '/')
        $settings = @{
            model = 'opus'
            hooks = @{ SessionStart = @(@{ hooks = @(@{ type = 'command'; command = ('run ' + $profile + '\.claude\hooks\x.ps1') }) }) }
            statusLine = @{ type = 'command'; command = ('node "' + $forward + '/.claude/statusline.js"') }
            enabledPlugins = [ordered]@{ 'alpha@market-one' = $true; 'beta@market-one' = $true; 'gamma@market-two' = $true; 'off@market-one' = $false }
        } | ConvertTo-Json -Depth 8
        New-TestFile (Join-Path $claude 'settings.json') $settings
        New-TestFile (Join-Path $claude 'CLAUDE.md') ("Notes live in $profile\notes.`n")
        New-TestFile (Join-Path $claude 'statusline.js') ("const p = '$escaped\\.claude';`n")
        New-TestFile (Join-Path $claude 'agents\worker.md') "---`nname: worker`n---`n"
        New-TestFile (Join-Path $claude 'agents\readme.txt') 'not an agent definition'
        New-TestFile (Join-Path $claude '.credentials.json') '{"claudeAiOauth":{"accessToken":"do-not-copy"}}'
        New-TestFile (Join-Path $claude 'history.jsonl') 'private history'
        New-TestFile (Join-Path $claude 'projects\p\memory.md') 'private memory'
        New-TestFile (Join-Path $claude 'hooks\x.ps1') 'hook script'
        New-TestFile (Join-Path $claude 'skills\synced\guid-1\SKILL.md') "---`nname: synced-one`ndescription: Synced skill`n---`n"
        New-TestFile (Join-Path $claude 'skills\tdd\SKILL.md') "---`nname: tdd`ndescription: Test-driven development.`n---`nbody`n"
        New-TestFile (Join-Path $profile '.agents\skills\other\SKILL.md') "---`nname: other`ndescription: >`n  Folded text`n  continues here.`n---`n"
        New-TestFile (Join-Path $claude 'plugins\known_marketplaces.json') (@{
            'market-one' = @{ source = @{ source = 'github'; repo = 'acme/market-one' }; installLocation = "$profile\.claude\plugins\x" }
            'market-two' = @{ source = @{ source = 'git'; url = 'https://example.com/m2.git' } }
        } | ConvertTo-Json -Depth 6)
        New-TestFile $lock (@{
            version = 3
            skills = [ordered]@{
                tdd = @{ source = 'acme/skills'; sourceType = 'github' }
                other = @{ source = 'acme/more'; sourceType = 'github' }
                'guid-1' = @{ source = 'acme/skills'; sourceType = 'github' }
                second = @{ source = 'acme/skills'; sourceType = 'github' }
            }
        } | ConvertTo-Json -Depth 6)
    }

    It 'copies only the allowlist and nothing private' {
        Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile | Out-Null
        (Get-TestTree $setup) -join ',' | Should Be 'agents\worker.md,CLAUDE.md,plugins.json,settings.json,skills.json,statusline.js'
    }

    It 'removes hooks and replaces the profile path in every form' {
        Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile | Out-Null
        $json = Get-Content (Join-Path $setup 'settings.json') -Raw | ConvertFrom-Json
        $json.PSObject.Properties['hooks'] | Should BeNullOrEmpty
        $json.model | Should Be 'opus'
        $json.statusLine.command | Should Be 'node "{{USERPROFILE_FORWARD}}/.claude/statusline.js"'
        (Get-Content (Join-Path $setup 'CLAUDE.md') -Raw) | Should Match ([regex]::Escape('{{USERPROFILE}}\notes.'))
        (Get-Content (Join-Path $setup 'statusline.js') -Raw) | Should Match ([regex]::Escape('{{USERPROFILE_ESCAPED}}\\.claude'))
        foreach ($file in (Get-ChildItem $setup -Recurse -File)) {
            $text = Get-Content $file.FullName -Raw
            $text | Should Not Match ([regex]::Escape($profile))
            $text | Should Not Match ([regex]::Escape($escaped))
            $text | Should Not Match ([regex]::Escape($forward))
        }
    }

    It 'writes the plugin list with marketplace sources for enabled plugins only' {
        Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile | Out-Null
        $plugins = Get-Content (Join-Path $setup 'plugins.json') -Raw | ConvertFrom-Json
        $plugins.marketplaces.Count | Should Be 2
        $plugins.marketplaces[0].source | Should Be 'acme/market-one'
        ($plugins.marketplaces[0].plugins -join ',') | Should Be 'alpha,beta'
        $plugins.marketplaces[1].source | Should Be 'https://example.com/m2.git'
        ($plugins.marketplaces[1].plugins -join ',') | Should Be 'gamma'
    }

    It 'builds the skill catalog from the lock file, selected by default, without synced skills' {
        Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile | Out-Null
        $catalog = @(Read-SkillCatalog (Join-Path $setup 'skills.json'))
        ($catalog | ForEach-Object Source) -join ',' | Should Be 'acme/skills,acme/more'
        ($catalog[0].Skills | ForEach-Object Name) -join ',' | Should Be 'tdd,second'
        $catalog[0].Skills[0].Description | Should Be 'Test-driven development.'
        $catalog[0].Skills[1].Description | Should Match 'acme/skills'
        $catalog[1].Skills[0].Description | Should Be 'Folded text continues here.'
        @($catalog | ForEach-Object { $_.Skills } | Where-Object { -not $_.Selected }).Count | Should Be 0
        (Get-Content (Join-Path $setup 'skills.json') -Raw) | Should Not Match 'guid-1'
    }

    It 'fails without writing anything when content looks like a credential' {
        $settings = Get-Content (Join-Path $claude 'settings.json') -Raw | ConvertFrom-Json
        $settings | Add-Member NoteProperty env ([pscustomobject]@{ SOME_VALUE = ('sk-ant-' + ('a' * 30)) })
        New-TestFile (Join-Path $claude 'settings.json') ($settings | ConvertTo-Json -Depth 8)
        { Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile } | Should Throw 'credential'
        Test-Path $setup | Should Be $false
    }

    It 'refuses a secret stored under a revealing settings key and does not echo it' {
        $settings = Get-Content (Join-Path $claude 'settings.json') -Raw | ConvertFrom-Json
        $settings | Add-Member NoteProperty env ([pscustomobject]@{ MY_SERVICE_TOKEN = 'plainvalue12345' })
        New-TestFile (Join-Path $claude 'settings.json') ($settings | ConvertTo-Json -Depth 8)
        $message = ''
        try { Export-ClaudeSetup -SourceClaudeDir $claude -SkillLockPath $lock -SetupDir $setup -SourceProfile $profile } catch { $message = $_.Exception.Message }
        $message | Should Match 'credential'
        $message | Should Not Match 'plainvalue12345'
        Test-Path $setup | Should Be $false
    }
}

Describe 'Reading the skill catalog' {
    $valid = @{ schemaVersion = 1; sources = @(
        @{ source = 'acme/skills'; skills = @(@{ name = 'one'; description = 'First'; selected = $true }, @{ name = 'two'; description = 'Second'; selected = $false }) },
        @{ source = 'https://example.com/s.git'; skills = @(@{ name = 'three'; description = 'Third'; selected = $true }) }
    ) }
    function Save-Catalog($document) { $file = Join-Path $TestDrive 'skills.json'; $document | ConvertTo-Json -Depth 8 | Set-Content $file -Encoding UTF8; $file }
    function Copy-Doc($document) { $document | ConvertTo-Json -Depth 8 | ConvertFrom-Json }

    It 'returns ordered sources and skills with their defaults' {
        $catalog = @(Read-SkillCatalog (Save-Catalog $valid))
        $catalog.Count | Should Be 2
        $catalog[0].Source | Should Be 'acme/skills'
        ($catalog[0].Skills | ForEach-Object Name) -join ',' | Should Be 'one,two'
        $catalog[0].Skills[0].Selected | Should Be $true
        $catalog[0].Skills[1].Selected | Should Be $false
        $catalog[0].Skills[1].Description | Should Be 'Second'
    }
    It 'rejects a missing file and malformed JSON' {
        { Read-SkillCatalog (Join-Path $TestDrive 'nope.json') } | Should Throw 'Cannot read skills.json'
        Set-Content (Join-Path $TestDrive 'broken.json') '{ nope'
        { Read-SkillCatalog (Join-Path $TestDrive 'broken.json') } | Should Throw 'Cannot read skills.json'
    }
    It 'rejects wrong schema versions and empty source lists' {
        $doc = Copy-Doc $valid; $doc.schemaVersion = 2
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'schemaVersion must be 1'
        { Read-SkillCatalog (Save-Catalog @{ schemaVersion = 1; sources = @() }) } | Should Throw 'sources must be a nonempty array'
    }
    It 'rejects invalid sources, duplicates, and skill sources without skills' {
        $doc = Copy-Doc $valid; $doc.sources[0].source = '--bad'
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'source must be'
        $doc = Copy-Doc $valid; $doc.sources[1].source = 'acme/skills'
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'duplicate source'
        $doc = Copy-Doc $valid; $doc.sources[0].skills = @()
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'skills must be a nonempty array'
    }
    It 'rejects invalid skill fields' {
        $doc = Copy-Doc $valid; $doc.sources[0].skills[0].name = '-x'
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'invalid name'
        $doc = Copy-Doc $valid; $doc.sources[0].skills[1].name = 'one'
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'duplicate skill'
        $doc = Copy-Doc $valid; $doc.sources[0].skills[0].description = ''
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'description'
        $doc = Copy-Doc $valid; $doc.sources[0].skills[0].selected = 'true'
        { Read-SkillCatalog (Save-Catalog $doc) } | Should Throw 'selected must be true or false'
    }
}

Describe 'Planning and applying the Claude setup' {
    $fixtureRoot = Join-Path $TestDrive 'tool fixtures'
    [void][IO.Directory]::CreateDirectory($fixtureRoot)
    $fakeSource = Get-Content (Join-Path $PSScriptRoot 'fixtures\FakeClaudeTool.cs') -Raw
    $fakeClaude = Join-Path $fixtureRoot 'claude.exe'
    $fakeNpx = Join-Path $fixtureRoot 'npx.exe'
    Add-Type -TypeDefinition $fakeSource -OutputAssembly $fakeClaude -OutputType ConsoleApplication
    Add-Type -TypeDefinition $fakeSource -OutputAssembly $fakeNpx -OutputType ConsoleApplication

    BeforeEach {
        $setup = Join-Path $TestDrive ('setup-' + [guid]::NewGuid().ToString('N'))
        $profile = Join-Path $TestDrive ('profile-' + [guid]::NewGuid().ToString('N'))
        $claudeDir = Join-Path $profile '.claude'
        $env:COMPACT_TEST_CALLS = Join-Path $fixtureRoot ([guid]::NewGuid().ToString('N') + '.txt')
        Remove-Item Env:\COMPACT_TEST_FAIL -ErrorAction SilentlyContinue
        $env:DO_NOT_TRACK = 'original'
        Remove-Item Env:\DISABLE_TELEMETRY -ErrorAction SilentlyContinue
        New-TestFile (Join-Path $setup 'CLAUDE.md') "Home is {{USERPROFILE}}`n"
        New-TestFile (Join-Path $setup 'settings.json') '{ "statusLine": { "command": "node \"{{USERPROFILE_FORWARD}}/.claude/statusline.js\"" }, "x": "{{USERPROFILE_ESCAPED}}\\.claude" }'
        New-TestFile (Join-Path $setup 'statusline.js') 'console.log(1)'
        New-TestFile (Join-Path $setup 'agents\worker.md') 'worker'
        New-TestFile (Join-Path $setup 'plugins.json') (@{ schemaVersion = 1; marketplaces = @(
            @{ name = 'm1'; source = 'acme/m1'; plugins = @('alpha', 'beta') },
            @{ name = 'm2'; source = 'https://example.com/m2.git'; plugins = @('gamma') }) } | ConvertTo-Json -Depth 6)
        New-TestFile (Join-Path $setup 'skills.json') (@{ schemaVersion = 1; sources = @(
            @{ source = 'acme/one'; skills = @(@{ name = 's1'; description = 'D1'; selected = $true }, @{ name = 's2'; description = 'D2'; selected = $true }, @{ name = 's3'; description = 'D3'; selected = $false }) },
            @{ source = 'acme/two'; skills = @(@{ name = 't1'; description = 'D4'; selected = $false }) },
            @{ source = 'acme/three'; skills = @(@{ name = 'u1'; description = 'D5'; selected = $true }) }) } | ConvertTo-Json -Depth 6)
        $catalog = @(Read-SkillCatalog (Join-Path $setup 'skills.json'))
    }

    It 'plans files, backups, plugins, and ticked skills without touching the Claude folder' {
        New-TestFile (Join-Path $claudeDir 'settings.json') 'old settings'
        $plan = Get-ClaudeSetupPlan -SetupDir $setup -ClaudeDir $claudeDir -Catalog $catalog
        ($plan.Files | ForEach-Object Path | Sort-Object) -join ',' | Should Be 'agents\worker.md,CLAUDE.md,settings.json,statusline.js'
        ($plan.Backups -join ',') | Should Be 'settings.json'
        ($plan.Plugins | ForEach-Object Name) -join ',' | Should Be 'alpha,beta,gamma'
        $plan.Skills.Count | Should Be 2
        $plan.Skills[0].Source | Should Be 'acme/one'
        ($plan.Skills[0].Names -join ',') | Should Be 's1,s2'
        (Get-Content (Join-Path $claudeDir 'settings.json') -Raw) | Should Be 'old settings'
        Test-Path (Join-Path $claudeDir 'CLAUDE.md') | Should Be $false
    }

    It 'fails the plan when the setup folder is missing or its plugin list is invalid' {
        { Get-ClaudeSetupPlan -SetupDir (Join-Path $TestDrive 'absent') -ClaudeDir $claudeDir } | Should Throw 'not found'
        Set-Content (Join-Path $setup 'plugins.json') '{ "schemaVersion": 5 }'
        { Get-ClaudeSetupPlan -SetupDir $setup -ClaudeDir $claudeDir -Catalog $catalog } | Should Throw 'plugins.json'
    }

    It 'fails the plan when settings.json is not valid JSON' {
        Set-Content (Join-Path $setup 'settings.json') '{ "model": '
        { Get-ClaudeSetupPlan -SetupDir $setup -ClaudeDir $claudeDir -Catalog $catalog } | Should Throw 'settings.json'
    }

    It 'writes setup files with the target profile and backs up only overwritten files' {
        New-TestFile (Join-Path $claudeDir 'CLAUDE.md') 'my old instructions'
        New-TestFile (Join-Path $claudeDir '.credentials.json') 'secret-bytes'
        New-TestFile (Join-Path $profile '.claude.json') 'account-bytes'
        $before = [IO.File]::ReadAllBytes((Join-Path $claudeDir '.credentials.json'))
        $warnings = @(Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx)
        $warnings.Count | Should Be 0
        (Get-Content (Join-Path $claudeDir 'CLAUDE.md') -Raw) | Should Be "Home is $profile`n"
        $settings = Get-Content (Join-Path $claudeDir 'settings.json') -Raw | ConvertFrom-Json
        $settings.statusLine.command | Should Be ('node "' + $profile.Replace('\', '/') + '/.claude/statusline.js"')
        $settings.x | Should Be ($profile + '\.claude')
        (Get-Content (Join-Path $claudeDir 'agents\worker.md') -Raw) | Should Be 'worker'
        $backups = @(Get-ChildItem (Join-Path $claudeDir 'backups') -Directory)
        $backups.Count | Should Be 1
        $backups[0].Name | Should Match '^compact-installer-'
        (Get-TestTree $backups[0].FullName) -join ',' | Should Be 'CLAUDE.md'
        (Get-Content (Join-Path $backups[0].FullName 'CLAUDE.md') -Raw) | Should Be 'my old instructions'
        [IO.File]::ReadAllBytes((Join-Path $claudeDir '.credentials.json')) -join ',' | Should Be ($before -join ',')
        (Get-Content (Join-Path $profile '.claude.json') -Raw) | Should Be 'account-bytes'
    }

    It 'installs plugins with claude, then one skills installer per source with ticked skills' {
        $warnings = @(Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx)
        $warnings.Count | Should Be 0
        $calls = @(Get-Content $env:COMPACT_TEST_CALLS | ForEach-Object { ($_ -split ' \| ')[0] })
        $calls -join "`n" | Should Be ((@(
            'claude plugin marketplace add acme/m1',
            'claude plugin install alpha',
            'claude plugin install beta',
            'claude plugin marketplace add https://example.com/m2.git',
            'claude plugin install gamma',
            'npx -y skills add acme/one -g -a claude-code -s s1 s2 -y',
            'npx -y skills add acme/three -g -a claude-code -s u1 -y') -join "`n"))
    }

    It 'disables telemetry for the skills installer only while it runs' {
        Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx | Out-Null
        $npxCalls = @(Get-Content $env:COMPACT_TEST_CALLS | Where-Object { $_ -like 'npx *' })
        $npxCalls.Count | Should Be 2
        foreach ($call in $npxCalls) { $call | Should Match 'DO_NOT_TRACK=1 DISABLE_TELEMETRY=1$' }
        $env:DO_NOT_TRACK | Should Be 'original'
        Test-Path Env:\DISABLE_TELEMETRY | Should Be $false
    }

    It 'reports a failing plugin or skill source as a setup warning and keeps going' {
        $env:COMPACT_TEST_FAIL = 'install alpha'
        $warnings = @(Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx)
        $warnings.Count | Should Be 1
        $warnings[0].Message | Should Match 'alpha'
        $env:COMPACT_TEST_FAIL = 'acme/one'
        $warnings = @(Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx)
        $warnings.Count | Should Be 1
        $warnings[0].Message | Should Match 'acme/one'
        $warnings[0].Detail | Should Match 'network unreachable'
        $calls = Get-Content $env:COMPACT_TEST_CALLS -Raw
        $calls | Should Match 'npx -y skills add acme/three'
    }

    It 'reports missing tools as setup warnings but still writes the files' {
        $warnings = @(Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog)
        $warnings.Count | Should Be 5
        Test-Path (Join-Path $claudeDir 'CLAUDE.md') | Should Be $true
        Test-Path $env:COMPACT_TEST_CALLS | Should Be $false
    }

    It 'does not run a skills installer when no skill is ticked' {
        foreach ($group in $catalog) { foreach ($skill in $group.Skills) { $skill.Selected = $false } }
        Invoke-ClaudeSetupApply -SetupDir $setup -TargetProfile $profile -Catalog $catalog -ClaudePath $fakeClaude -NpxPath $fakeNpx | Out-Null
        (Get-Content $env:COMPACT_TEST_CALLS -Raw) | Should Not Match 'npx'
    }
}

Remove-Item Env:\COMPACT_TEST_CALLS, Env:\COMPACT_TEST_FAIL, Env:\DO_NOT_TRACK, Env:\DISABLE_TELEMETRY -ErrorAction SilentlyContinue
