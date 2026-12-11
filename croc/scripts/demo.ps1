#Requires -Version 7.0
param(
    [Parameter(Mandatory)][string] $Binary,
    [string] $Benchmark,
    [switch] $Automatic
)

$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath $Binary).Path
$folder = [IO.Directory]::CreateTempSubdirectory('croc-agile-demo-')
$processes = [Collections.Generic.List[Diagnostics.Process]]::new()
$previous = @{}
$envNames = @('CROC_SECRET','CROC_CONFIG_DIR','SOCKS5_PROXY','HTTP_PROXY','HTTPS_PROXY','ALL_PROXY','UMAMI_URL','UMAMI_WEBSITE_ID','SITE_URL')
foreach ($name in $envNames) {
    $previous[$name] = [Environment]::GetEnvironmentVariable($name)
}

function Pause-Demo([string] $Message) {
    Write-Host $Message
    if (-not $Automatic) {
        [void](Read-Host 'Enter để tiếp tục')
    }
}

function Start-Croc([string] $Name, [string[]] $Command, [string] $WorkingDirectory) {
    $params = @{
        FilePath = $exe
        ArgumentList = ($Command | ForEach-Object { if ($_ -match '\s|^$') { '"' + $_ + '"' } else { $_ } })
        WorkingDirectory = $WorkingDirectory
        WindowStyle = 'Hidden'
        RedirectStandardOutput = Join-Path $folder.FullName "$Name.stdout.log"
        RedirectStandardError = Join-Path $folder.FullName "$Name.stderr.log"
        PassThru = $true
    }
    $child = Start-Process @params
    $processes.Add($child)
    return $child
}

function Stop-Croc([Diagnostics.Process] $Child) {
    if (-not $Child.HasExited) {
        $Child.Kill()
    }
    $Child.WaitForExit()
}

function Join-Transfer([Diagnostics.Process] $Sender, [Diagnostics.Process] $Receiver) {
    if (-not $Receiver.WaitForExit(40000) -or -not $Sender.WaitForExit(10000) -or
        $Sender.ExitCode -ne 0 -or $Receiver.ExitCode -ne 0) {
        throw "Transfer failed. See logs in $($folder.FullName)"
    }
}

function Start-Transfer([string] $Name, [int] $Interval, [switch] $Throttle, [switch] $DebugReceiver) {
    $env:CROC_SECRET = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(2)) + '-' +
        [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(12))
    $limit = if ($Throttle) { @('--throttleUpload', '4M') } else { @() }
    $debug = if ($DebugReceiver) { @('--debug') } else { @() }
    $sender = Start-Croc "$Name-sender" ($common + $limit + @('--agile-chunks', "$Interval", 'send', '--no-local',
        '--transport', 'relay', '--no-multi', '--hash', 'highway', 'fixture.bin')) $folder.FullName
    $receiver = Start-Croc "$Name-receiver" ($common + $debug + @('--ip', $address, '--out', $out)) $out
    return $sender, $receiver
}

function Show-Result([string] $Name) {
    Get-Content -Raw -LiteralPath (Join-Path $folder.FullName "$Name-sender.stderr.log") |
        Select-String -Pattern '\[agile\][^\r\n]+' -AllMatches |
        ForEach-Object { $_.Matches.Value }
    $received = (Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash
    if ($received -ne $expected) {
        throw "SHA-256 mismatch. See logs in $($folder.FullName)"
    }
    Write-Host "SHA-256 khớp $received"
}

try {
    foreach ($name in $envNames) { [Environment]::SetEnvironmentVariable($name, $null) }
    $env:CROC_CONFIG_DIR = [IO.Directory]::CreateDirectory((Join-Path $folder.FullName 'config')).FullName
    $env:HTTP_PROXY = 'http://127.0.0.1:1'
    $env:HTTPS_PROXY = 'http://127.0.0.1:1'
    $out = [IO.Directory]::CreateDirectory((Join-Path $folder.FullName 'received')).FullName
    $source = Join-Path $folder.FullName 'fixture.bin'
    $target = Join-Path $out 'fixture.bin'
    [IO.File]::WriteAllBytes($source, [Security.Cryptography.RandomNumberGenerator]::GetBytes(20000000))
    $expected = (Get-FileHash -Algorithm SHA256 -LiteralPath $source).Hash
    $address = '127.0.0.1:19009'
    $common = @('--relay', $address, '--relay6', '', '--agile', 'both', '--yes', '--overwrite',
        '--no-update-check', '--ignore-stdin', '--disable-clipboard', '--no-compress')
    $relay = Start-Croc 'relay' @('relay', '--host', '127.0.0.1', '--ports', '19009,19010') $folder.FullName
    $deadline = [DateTime]::UtcNow.AddSeconds(8)
    do {
        if ($relay.HasExited) { throw 'Loopback relay failed to start' }
        $listening = @(netstat.exe -ano -p tcp | Where-Object { $_ -match "LISTENING\s+$($relay.Id)\s*$" })
        if ($listening.Count -eq 2) { break }
        Start-Sleep -Milliseconds 100
    } while ([DateTime]::UtcNow -lt $deadline)
    if ($listening.Count -ne 2 -or @($listening | Where-Object { $_ -notmatch '127\.0\.0\.1:190(09|10)\s' }).Count) {
        throw 'Expected two IPv4 loopback listeners for the relay'
    }
    Pause-Demo 'Relay loopback đã sẵn sàng. Bắt đầu demo AES-GCM → ChaCha20-Poly1305.'
    $sender, $receiver = Start-Transfer 'rotate' 100
    Join-Transfer $sender $receiver
    Show-Result 'rotate'
    Remove-Item -LiteralPath $target

    Pause-Demo 'Dừng sender giữa chừng, sau đó thử lại trên tệp nhận dở.'
    $sender, $receiver = Start-Transfer 'partial' 100 -Throttle
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    do {
        $written = $false
        if (Test-Path -LiteralPath $target) {
            $inputFile = [IO.File]::Open($target, 'Open', 'Read', 'ReadWrite')
            try {
                [void]$inputFile.Seek(8000000, 'Begin')
                $buffer = [byte[]]::new(4096)
                [void]$inputFile.Read($buffer, 0, $buffer.Length)
                $written = -not [Linq.Enumerable]::SequenceEqual[byte]($buffer, [byte[]]::new($buffer.Length))
            } finally {
                $inputFile.Dispose()
            }
        }
        if (-not $written) { Start-Sleep -Milliseconds 50 }
    } while (-not $written -and -not $sender.HasExited -and [DateTime]::UtcNow -lt $deadline)
    if (-not $written -or $sender.HasExited) { throw 'Did not reach the expected interruption point' }
    Stop-Croc $sender
    Stop-Croc $receiver
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash -eq $expected) {
        throw 'Transfer already completed before interruption'
    }
    $sender, $receiver = Start-Transfer 'resume' 100 -DebugReceiver
    Join-Transfer $sender $receiver
    $requests = Select-String -LiteralPath (Join-Path $folder.FullName 'resume-receiver.stdout.log') -Pattern 'sending recipient ready with (\d+) chunks'
    $count = if ($requests) { [int]$requests[0].Matches[0].Groups[1].Value } else { 0 }
    $total = [int][Math]::Ceiling(20000000 / 32768)
    if ($count -lt 1 -or $count -ge $total) { throw 'Receiver did not reuse the partial file' }
    Write-Host "Yêu cầu lại $count/$total chunk"
    Show-Result 'resume'

    if ($Benchmark) {
        Pause-Demo 'Thông lượng trung vị, đơn vị MB/s'
        Import-Csv -LiteralPath $Benchmark | Where-Object { $_.reconnects -eq '0' -and $_.agile_timeouts -eq '0' } |
            Group-Object MB, mode | ForEach-Object {
                $speed = @($_.Group.MB_per_s | ForEach-Object { [double]$_ } | Sort-Object)
                $idx = [int][Math]::Floor($speed.Count / 2)
                $median = if ($speed.Count % 2) { $speed[$idx] } else { ($speed[$idx - 1] + $speed[$idx]) / 2 }
                [pscustomobject]@{ Case = $_.Name; Runs = $speed.Count; Median = $median }
            } | Format-Table
    }
    Write-Host "Bằng chứng demo tại $($folder.FullName)"
} finally {
    foreach ($child in $processes) { Stop-Croc $child }
    foreach ($path in @($source, $target)) {
        if ($path -and (Test-Path -LiteralPath $path -PathType Leaf)) {
            Remove-Item -LiteralPath $path
        }
    }
    foreach ($name in $envNames) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
}
