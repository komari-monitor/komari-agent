# Komari PowerShell Shell Integration (OSC 633)
# 兼容 Windows PowerShell 5.1 与 PowerShell 7+

if ($env:KOMARI_SHELL_INTEGRATION -eq "1") {
    return
}
$env:KOMARI_SHELL_INTEGRATION = "1"

$script:__komariEsc = [char]0x1b
$script:__komariBel = [char]0x07
$script:__komariInitialized = $false
$script:__komariCmdPending = $false
$script:__komariLastHistoryId = -1

function script:ConvertTo-KomariEscapedValue {
    param([string]$Value)
    if ([string]::IsNullOrEmpty($Value)) {
        return ""
    }
    if ($Value.Length -gt 2048) {
        $Value = $Value.Substring(0, 2048)
    }
    return $Value.Replace('\', '\\').Replace(';', '\x3b').Replace("`n", '\x0a').Replace("`r", '\x0d')
}

# 若存在 PSConsoleHostReadLine（PSReadLine），先挂钩以便命令回车执行前实时上报 633;E 与 633;C
if (Get-Command PSConsoleHostReadLine -ErrorAction SilentlyContinue) {
    $script:__komariOrigReadLine = $function:PSConsoleHostReadLine
    function global:PSConsoleHostReadLine {
        $line = & $script:__komariOrigReadLine
        if (-not [string]::IsNullOrWhiteSpace($line)) {
            $script:__komariCmdPending = $true
            $cmdEsc = script:ConvertTo-KomariEscapedValue $line
            [Console]::Write("$script:__komariEsc]633;E;$cmdEsc$script:__komariBel$script:__komariEsc]633;C$script:__komariBel")
        }
        return $line
    }
}

$script:__komariOrigPrompt = $function:prompt

function global:prompt {
    $lastSuccess = $?
    $lastExitCode = $global:LASTEXITCODE
    $exitCode = if ($lastSuccess) { 0 } elseif ($null -ne $lastExitCode -and $lastExitCode -ne 0) { $lastExitCode } else { 1 }

    $out = ""
    if ($script:__komariInitialized) {
        $latestHistory = Get-History -Count 1 -ErrorAction SilentlyContinue
        $hasNewHistory = ($null -ne $latestHistory -and $latestHistory.Id -ne $script:__komariLastHistoryId)
        if ($hasNewHistory) {
            $script:__komariLastHistoryId = $latestHistory.Id
        }
        if ($script:__komariCmdPending) {
            $script:__komariCmdPending = $false
            $out += "$script:__komariEsc]633;D;$exitCode$script:__komariBel"
        } elseif ($hasNewHistory) {
            $cmdEsc = script:ConvertTo-KomariEscapedValue $latestHistory.CommandLine
            $out += "$script:__komariEsc]633;E;$cmdEsc$script:__komariBel$script:__komariEsc]633;C$script:__komariBel"
            $out += "$script:__komariEsc]633;D;$exitCode$script:__komariBel"
        } else {
            $out += "$script:__komariEsc]633;D$script:__komariBel"
        }
    }
    $script:__komariInitialized = $true

    $cwd = (Get-Location).Path
    $cwdEsc = script:ConvertTo-KomariEscapedValue $cwd
    $out += "$script:__komariEsc]633;P;Cwd=$cwdEsc$script:__komariBel"
    $out += "$script:__komariEsc]633;A$script:__komariBel"

    if ($null -ne $script:__komariOrigPrompt) {
        $promptText = & $script:__komariOrigPrompt
    } else {
        $promptText = "PS $cwd> "
    }
    if ($null -eq $promptText) {
        $promptText = ""
    }

    $out += "$promptText$script:__komariEsc]633;B$script:__komariBel"
    $global:LASTEXITCODE = $lastExitCode
    return $out
}
