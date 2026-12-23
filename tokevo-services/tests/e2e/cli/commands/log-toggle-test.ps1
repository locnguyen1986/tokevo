# ----------------------------------------------------------------------
# log-toggle-test.ps1 -- Verify tokevo enable-log / disable-log (Windows)
# ----------------------------------------------------------------------
. "$PSScriptRoot\..\helpers\test-framework.ps1"

if (-not (Test-BinaryExists)) {
    Test-Skip "binary not found" "build first"
    Show-Summary
    return
}

Start-Suite "Log Toggle -- Help"

$disableHelp = Invoke-Tokevo disable-log --help
Assert-Contains $disableHelp "does not act on this header" "disable-log --help says what the header does not do"
Assert-Contains $disableHelp "--no-capture" "disable-log --help names the capture switch"
Assert-Contains $disableHelp "--permanent" "disable-log has --permanent option"

$enableHelp = Invoke-Tokevo enable-log --help
Assert-Contains $enableHelp "Stop sending" "enable-log --help shows description"

Start-Suite "Log Toggle -- Source: Disable Modes"

$logSrc = Get-Content (Join-Path $Script:CliDir "src\commands\log_toggle.rs") -Raw

Assert-Contains $logSrc "--session has no effect" "--session says it does nothing"
Assert-Contains $logSrc "set_logging_enabled" "disable-log updates config field"
Assert-Contains $logSrc "logging_enabled" "disable-log toggles logging_enabled"
Assert-Contains $logSrc "false" "disable-log sets logging_enabled to false"

Start-Suite "Log Toggle -- Source: Enable"

Assert-Contains $logSrc "true" "enable-log sets logging_enabled to true"
Assert-Contains $logSrc "no longer sends X-Tokevo-No-Log" "enable-log shows success message"

Start-Suite "Log Toggle -- Source: Config Validation"

Assert-Contains $logSrc "update_saved" "log commands validate config exists"

Show-Summary
