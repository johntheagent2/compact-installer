$root = Split-Path $PSScriptRoot -Parent
Import-Module (Join-Path $root 'src\Installer.psm1') -Force
Import-Module (Join-Path $root 'src\Destination.psm1') -Force
Import-Module (Join-Path $root 'src\DryRun.psm1') -Force
Import-Module (Join-Path $root 'src\ClaudeSetup.psm1') -Force
Describe 'Dry-run verification' {
    $fake = Join-Path $TestDrive 'winget.exe'
    Add-Type -TypeDefinition (Get-Content (Join-Path $PSScriptRoot 'fixtures\FakeWinGet.cs') -Raw) -OutputAssembly $fake -OutputType ConsoleApplication
    BeforeEach {
        Mock Write-Host {} -ModuleName Installer
        Mock Get-DestinationDisks { [pscustomobject]@{ Root = 'C:\' } } -ModuleName DryRun
        $env:COMPACT_TEST_CALLS = Join-Path $TestDrive ([guid]::NewGuid().ToString('N') + '.txt')
        $env:COMPACT_TEST_SCENARIO = 'success'
        $log = New-RunLog $TestDrive
    }
    It 'verifies a pinned package without executing an installer or creating app directories' {
        $apps = @(Get-AppCatalog)
        Invoke-InstallationDryRun @($apps[3]) 'C:\' $fake $log | Should Be $true
        $calls = Get-Content $env:COMPACT_TEST_CALLS -Raw
        $calls | Should Match 'show --id UniKey.UniKey'
        $calls | Should Match '--version 4.6.230919 --architecture x64'
        $calls | Should Not Match '(?m)^install '
        (Get-Content $log -Raw) | Should Match 'winget install'
    }
    It 'blocks installation when package verification fails' {
        $env:COMPACT_TEST_SCENARIO = 'missing-package'
        Invoke-InstallationDryRun @(@(Get-AppCatalog)[0]) 'C:\' $fake $log | Should Be $false
        (Get-Content $env:COMPACT_TEST_CALLS -Raw) | Should Not Match '(?m)^install '
    }
    Context 'Claude setup' {
        BeforeEach {
            $setup = Join-Path $TestDrive ('setup-' + [guid]::NewGuid().ToString('N'))
            $claudeDir = Join-Path $TestDrive ('claude-' + [guid]::NewGuid().ToString('N'))
            [void][IO.Directory]::CreateDirectory((Join-Path $setup 'agents'))
            [void][IO.Directory]::CreateDirectory($claudeDir)
            Set-Content (Join-Path $setup 'CLAUDE.md') 'new'
            Set-Content (Join-Path $setup 'settings.json') '{}'
            Set-Content (Join-Path $setup 'agents\worker.md') 'w'
            Set-Content (Join-Path $claudeDir 'CLAUDE.md') 'old'
            Set-Content (Join-Path $setup 'plugins.json') '{ "schemaVersion": 1, "marketplaces": [ { "name": "m1", "source": "acme/m1", "plugins": ["alpha"] } ] }'
            Set-Content (Join-Path $setup 'skills.json') '{ "schemaVersion": 1, "sources": [ { "source": "acme/one", "skills": [ { "name": "s1", "description": "D", "selected": true }, { "name": "s2", "description": "D", "selected": false } ] } ] }'
            $claudeApp = @(Get-AppCatalog) | Where-Object Name -eq 'Claude Code'
        }
        It 'lists files to write, files to back up, plugins, and ticked skills' {
            Invoke-InstallationDryRun -Apps @($claudeApp) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir $setup -ClaudeDir $claudeDir | Should Be $true
            $text = Get-Content $log -Raw
            $text | Should Match 'Claude setup: PASS'
            $text | Should Match 'Write: agents\\worker\.md'
            $text | Should Match 'Write: settings\.json'
            $text | Should Match 'Back up: CLAUDE\.md'
            $text | Should Not Match 'Back up: settings\.json'
            $text | Should Match 'Plugin: alpha \(acme/m1\)'
            $text | Should Match 'Skills from acme/one: s1'
            $text | Should Not Match 's2'
        }
        It 'labels an app that was added for Claude Code' {
            $node = @(Get-AppCatalog) | Where-Object Name -eq 'Node.js'
            $node.AddedFor = 'Claude Code'
            Invoke-InstallationDryRun -Apps @($node, $claudeApp) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir $setup -ClaudeDir $claudeDir | Should Be $true
            (Get-Content $log -Raw) | Should Match 'Node\.js: PASS - App default location \(added for Claude Code\)'
        }
        It 'does not contact the skills installer or claude' {
            Invoke-InstallationDryRun -Apps @($claudeApp) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir $setup -ClaudeDir $claudeDir | Out-Null
            (Get-Content $env:COMPACT_TEST_CALLS -Raw) | Should Not Match 'npx|claude plugin'
        }
        It 'fails when the Claude setup folder is missing' {
            Invoke-InstallationDryRun -Apps @($claudeApp) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir (Join-Path $TestDrive 'absent') -ClaudeDir $claudeDir | Should Be $false
            (Get-Content $log -Raw) | Should Match 'Claude setup: FAILED'
        }
        It 'fails when the skill catalog is invalid' {
            Set-Content (Join-Path $setup 'skills.json') '{ "schemaVersion": 9 }'
            Invoke-InstallationDryRun -Apps @($claudeApp) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir $setup -ClaudeDir $claudeDir | Should Be $false
            (Get-Content $log -Raw) | Should Match 'schemaVersion must be 1'
        }
        It 'ignores the Claude setup when Claude Code is not selected' {
            Invoke-InstallationDryRun -Apps @(@(Get-AppCatalog)[0]) -Disk 'C:\' -WingetPath $fake -LogPath $log -SetupDir (Join-Path $TestDrive 'absent') -ClaudeDir $claudeDir | Should Be $true
        }
    }
}
Remove-Item Env:\COMPACT_TEST_SCENARIO, Env:\COMPACT_TEST_CALLS -ErrorAction SilentlyContinue
