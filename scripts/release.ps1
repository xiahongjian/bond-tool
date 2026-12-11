<#
.SYNOPSIS
    在 Windows 上打包 bond-tool，目标固定为 linux/amd64。

.DESCRIPTION
    与 scripts/release.sh 等价的 PowerShell 实现：解析版本、组装 staging、
    交叉编译、生成 tar.gz 与 SHA256SUMS，并校验归档内容。

    依赖 Git for Windows 自带的 GNU tar / cygpath（不调用 bash）；权限位由脚本直接修正。

.PARAMETER Version
    手工指定版本，如 v2.1.0。默认按精确 tag > git describe > 源码默认值解析。

.PARAMETER Out
    产物输出目录，默认 dist。

.PARAMETER DryRun
    只打印打包计划，不写任何文件。

.PARAMETER KeepStaging
    打包成功后保留 staging 目录，便于排查。

.PARAMETER Go
    go 可执行文件名或路径，默认 go。

.PARAMETER GitRoot
    Git for Windows 安装目录；默认从 git 命令位置推断。

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\release.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\release.ps1 -Version v2.1.0

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts\release.ps1 -DryRun
#>

[CmdletBinding()]
param(
    [string]$Version,
    [string]$Out = 'dist',
    [switch]$DryRun,
    [switch]$KeepStaging,
    [string]$Go = 'go',
    [string]$GitRoot
)

$ErrorActionPreference = 'Stop'

$AppName = 'bond-tool'
$VersionPkg = 'bond-tool/internal/version'
$Goos = 'linux'
$Goarch = 'amd64'
$RequiredFiles = @(
    'README.md'
    'LICENSE'
    'docs/doc.md'
    'docs/troubleshooting.md'
    'docs/examples/ifcfg-bond0'
    'docs/examples/ifcfg-enp1s0'
    'docs/examples/60-bond-bond0.yaml'
)

function Write-Step {
    param([string]$Message)
    Write-Host ''
    Write-Host "==> $Message" -ForegroundColor Cyan
}

function Write-Info {
    param([string]$Message)
    Write-Host "    $Message"
}

function Fail {
    param([string]$Message)
    throw $Message
}

function Assert-ExitZero {
    param([string]$What)
    if ($LASTEXITCODE -ne 0) {
        Fail "$What 失败（退出码 $LASTEXITCODE）"
    }
}

function Get-GitText {
    param([string[]]$GitArgs)

    if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
        return $null
    }
    $text = (& git @GitArgs 2>$null | Out-String -Width 4096).Trim()
    if ($LASTEXITCODE -ne 0) {
        return $null
    }
    return $text
}

function Get-SourceVersion {
    $path = 'internal/version/version.go'
    if (-not (Test-Path -LiteralPath $path)) {
        return $null
    }
    $match = Select-String -LiteralPath $path -Pattern '^var Version = "(.*)"$' | Select-Object -First 1
    if ($null -ne $match -and $match.Matches.Count -gt 0) {
        return $match.Matches[0].Groups[1].Value
    }
    return $null
}

function Resolve-Version {
    if (-not [string]::IsNullOrWhiteSpace($Version)) {
        return $Version
    }
    if (-not [string]::IsNullOrWhiteSpace($env:VERSION)) {
        return $env:VERSION
    }

    $dirty = ''
    $status = Get-GitText @('status', '--porcelain')
    if (-not [string]::IsNullOrWhiteSpace($status)) {
        $dirty = '-dirty'
    }

    $exact = Get-GitText @('describe', '--tags', '--exact-match')
    if (-not [string]::IsNullOrWhiteSpace($exact)) {
        return "$exact$dirty"
    }

    $desc = Get-GitText @('describe', '--tags', '--dirty')
    if (-not [string]::IsNullOrWhiteSpace($desc)) {
        return $desc
    }

    $sha = Get-GitText @('rev-parse', '--short=7', 'HEAD')
    if (-not [string]::IsNullOrWhiteSpace($sha)) {
        return "v0.0.0-dev+g$sha$dirty"
    }

    $fallback = Get-SourceVersion
    if ([string]::IsNullOrWhiteSpace($fallback)) {
        $fallback = '0.0.0-dev'
    }
    return $fallback
}

function Assert-RequiredFiles {
    $missing = @($RequiredFiles | Where-Object { -not (Test-Path -LiteralPath $_ -PathType Leaf) })
    if ($missing.Count -gt 0) {
        Fail "缺少必需文件：`n  $($missing -join "`n  ")"
    }
}

function Resolve-GitUsrBin {
    param([string]$Root)

    $candidates = New-Object 'System.Collections.Generic.List[string]'
    if (-not [string]::IsNullOrWhiteSpace($Root)) {
        [void]$candidates.Add($Root)
    }

    $gitCmd = Get-Command git -ErrorAction SilentlyContinue
    if ($gitCmd) {
        $dir = Split-Path -Parent $gitCmd.Source
        [void]$candidates.Add($dir)
        [void]$candidates.Add((Split-Path -Parent $dir))
        [void]$candidates.Add((Split-Path -Parent (Split-Path -Parent $dir)))
    }

    foreach ($p in @($env:ProgramFiles, ${env:ProgramFiles(x86)}, "$env:LOCALAPPDATA\Programs\Git")) {
        if (-not [string]::IsNullOrWhiteSpace($p)) {
            [void]$candidates.Add($p)
        }
    }

    foreach ($c in $candidates) {
        if ([string]::IsNullOrWhiteSpace($c)) { continue }
        $u = Join-Path $c 'usr\bin'
        if ((Test-Path -LiteralPath (Join-Path $u 'tar.exe')) -and
            (Test-Path -LiteralPath (Join-Path $u 'cygpath.exe'))) {
            return $u
        }
    }

    Fail '找不到 Git for Windows 的 usr\bin（需要 GNU tar/cygpath），可用 -GitRoot 指定 Git 安装目录'
}

function Initialize-Tools {
    $usrBin = Resolve-GitUsrBin -Root $GitRoot
    $script:Tar = Join-Path $usrBin 'tar.exe'
    $script:Cygpath = Join-Path $usrBin 'cygpath.exe'

    if (-not (Test-Path -LiteralPath (Join-Path $usrBin 'gzip.exe'))) {
        Fail "缺少 gzip.exe：$usrBin"
    }
    $env:PATH = "$usrBin$([IO.Path]::PathSeparator)$env:PATH"

    $tarVersion = (& $script:Tar --version 2>&1 | Out-String -Width 4096)
    Assert-ExitZero 'tar --version'
    if ($tarVersion -notmatch 'GNU tar') {
        Fail "需要 GNU tar，当前是：$($tarVersion.Split("`n")[0])"
    }

    $goCmd = Get-Command $Go -ErrorAction SilentlyContinue
    if (-not $goCmd) {
        Fail "找不到 go 命令（可用 -Go 指定路径）"
    }
    $script:GoBin = $goCmd.Source
}

function Convert-ToMsysPath {
    param([string]$Path)

    $full = [IO.Path]::GetFullPath($Path)
    $converted = (& $script:Cygpath -u $full 2>$null | Out-String -Width 4096).Trim()
    Assert-ExitZero "cygpath 转换 $full"
    if ([string]::IsNullOrWhiteSpace($converted)) {
        Fail "cygpath 转换失败：$full"
    }
    return $converted
}

function Read-OctalValue {
    param([byte[]]$Bytes, [int]$Offset, [int]$Length)
    $text = [Text.Encoding]::ASCII.GetString($Bytes, $Offset, $Length).Trim([char[]]@([char]0, [char]32))
    if ([string]::IsNullOrWhiteSpace($text)) { return 0 }
    return [Convert]::ToInt64($text, 8)
}

function Write-OctalField {
    param([byte[]]$Header, [int]$Offset, [int]$Length, [long]$Value)
    $text = [Convert]::ToString($Value, 8).PadLeft($Length - 1, '0')
    for ($i = 0; $i -lt $Length - 1; $i++) {
        $Header[$Offset + $i] = [byte][char]$text[$i]
    }
    $Header[$Offset + $Length - 1] = 0
}

function Write-TarChecksum {
    param([byte[]]$Header)
    for ($i = 148; $i -lt 156; $i++) { $Header[$i] = 32 }
    $sum = 0
    foreach ($b in $Header) { $sum += $b }
    $text = [Convert]::ToString($sum, 8).PadLeft(6, '0')
    for ($i = 0; $i -lt 6; $i++) {
        $Header[148 + $i] = [byte][char]$text[$i]
    }
    $Header[154] = 0
    $Header[155] = 32
}

function Get-TarEntryName {
    param([byte[]]$Header)
    $trim = [char[]]@([char]0, [char]32)
    $name = [Text.Encoding]::ASCII.GetString($Header, 0, 100).Trim($trim)
    $prefix = [Text.Encoding]::ASCII.GetString($Header, 345, 155).Trim($trim)
    if (-not [string]::IsNullOrEmpty($prefix)) {
        $name = "$prefix/$name"
    }
    return $name
}

function Write-GzipTarWithModes {
    param([string]$TarFile, [string]$GzipFile, [hashtable]$ModesByPath)

    $bytes = [IO.File]::ReadAllBytes($TarFile)
    $pos = 0
    while (($pos + 512) -le $bytes.Length) {
        $header = New-Object byte[] 512
        [Array]::Copy($bytes, $pos, $header, 0, 512)

        $isEmpty = $true
        foreach ($b in $header) { if ($b -ne 0) { $isEmpty = $false; break } }
        if ($isEmpty) { break }

        $name = Get-TarEntryName -Header $header
        if ($ModesByPath.ContainsKey($name)) {
            Write-OctalField -Header $header -Offset 100 -Length 8 -Value $ModesByPath[$name]
            Write-TarChecksum -Header $header
            [Array]::Copy($header, 0, $bytes, $pos, 512)
        }

        $size = Read-OctalValue -Bytes $header -Offset 124 -Length 12
        $type = [char]$header[156]
        $pos += 512
        if ($type -ne '5') {
            $pos += [int]([Math]::Ceiling($size / 512.0) * 512)
        }
    }

    $stream = [IO.File]::Create($GzipFile)
    try {
        $gzip = New-Object IO.Compression.GZipStream($stream, [IO.Compression.CompressionLevel]::Optimal)
        try {
            $gzip.Write($bytes, 0, $bytes.Length)
        } finally {
            $gzip.Dispose()
        }
    } finally {
        $stream.Dispose()
    }
}

function Show-DryRun {
    Write-Step '打包计划（dry-run，不会写入任何文件）'
    Write-Info "仓库根目录：$(Get-Location)"
    Write-Info "版本：$BinVersion（包名使用 $VersionTag）"
    Write-Info "目标平台：$Goos/$Goarch"
    Write-Info "产物：$Archive"
    Write-Info "校验：$Checksums"
    Write-Info "包内目录：$PkgName/"
    Write-Info "包内文件："
    Write-Info "  $AppName（0755）"
    foreach ($f in $RequiredFiles) {
        Write-Info "  $f（0644）"
    }
    Write-Info '编译命令：'
    Write-Info "  CGO_ENABLED=0 GOOS=$Goos GOARCH=$Goarch $Go build -trimpath -ldflags ""-s -w -X ${VersionPkg}.Version=${BinVersion}"" -o $Stage/$AppName ."
    Write-Info '归档命令：'
    Write-Info "  GNU tar --sort=name --owner=0 --group=0 --numeric-owner --mtime=@$Epoch -cf $RawArchive -C $StageRoot $PkgName"
    Write-Info "  修正 tar 权限位并 gzip 压缩为 $Archive"
    Write-Host ''
}

$oldPath = $env:PATH
$pushed = $false

try {
    $scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
    $rootFromGit = Get-GitText @('-C', $scriptDir, 'rev-parse', '--show-toplevel')
    if ([string]::IsNullOrWhiteSpace($rootFromGit)) {
        $repoRoot = (Resolve-Path (Join-Path $scriptDir '..')).Path
    } else {
        $repoRoot = $rootFromGit
    }

    Push-Location -LiteralPath $repoRoot
    $pushed = $true

    $versionRaw = Resolve-Version
    $VersionTag = $versionRaw.Trim()
    if (-not $VersionTag.StartsWith('v')) {
        $VersionTag = "v$VersionTag"
    }
    $BinVersion = $VersionTag.Substring(1)

    $PkgName = "$AppName-$VersionTag-$Goos-$Goarch"
    $StageRoot = Join-Path $Out 'stage'
    $Stage = Join-Path $StageRoot $PkgName
    $RawArchive = Join-Path $Out "$PkgName.tar"
    $Archive = Join-Path $Out "$PkgName.tar.gz"
    $Checksums = Join-Path $Out 'SHA256SUMS'

    $Epoch = Get-GitText @('log', '-1', '--format=%ct')
    if ([string]::IsNullOrWhiteSpace($Epoch)) {
        $Epoch = '0'
    }

    if ($DryRun) {
        Show-DryRun
        return
    }

    Initialize-Tools

    Write-Step '检查环境'
    Write-Info "go：$script:GoBin"
    Write-Info "tar：$script:Tar"
    Assert-RequiredFiles

    $status = Get-GitText @('status', '--porcelain')
    if (-not [string]::IsNullOrWhiteSpace($status)) {
        Write-Info '提示：工作区有未提交改动，版本号标记为 -dirty'
    }

    Write-Step '准备 staging 目录'
    if (Test-Path -LiteralPath $StageRoot) {
        Remove-Item -LiteralPath $StageRoot -Recurse -Force
    }
    foreach ($f in $RequiredFiles) {
        $dest = Join-Path $Stage $f
        New-Item -ItemType Directory -Path (Split-Path -Parent $dest) -Force | Out-Null
        Copy-Item -LiteralPath $f -Destination $dest -Force
    }
    Write-Info $Stage

    Write-Step "编译 $Goos/$Goarch（版本 $BinVersion）"
    $envNames = @('CGO_ENABLED', 'GOOS', 'GOARCH')
    $savedEnv = @{}
    foreach ($n in $envNames) {
        $savedEnv[$n] = [Environment]::GetEnvironmentVariable($n)
    }
    try {
        [Environment]::SetEnvironmentVariable('CGO_ENABLED', '0')
        [Environment]::SetEnvironmentVariable('GOOS', $Goos)
        [Environment]::SetEnvironmentVariable('GOARCH', $Goarch)
        & $script:GoBin build -trimpath -ldflags "-s -w -X ${VersionPkg}.Version=${BinVersion}" -o (Join-Path $Stage $AppName) .
        Assert-ExitZero 'go build'
    } finally {
        foreach ($n in $envNames) {
            [Environment]::SetEnvironmentVariable($n, $savedEnv[$n])
        }
    }
    Write-Step '归档'
    $rawArchiveMsys = Convert-ToMsysPath $RawArchive
    $archiveMsys = Convert-ToMsysPath $Archive
    $stageRootMsys = Convert-ToMsysPath $StageRoot
    foreach ($p in @($RawArchive, $Archive)) {
        if (Test-Path -LiteralPath $p) {
            Remove-Item -LiteralPath $p -Force
        }
    }
    & $script:Tar --sort=name --owner=0 --group=0 --numeric-owner "--mtime=@$Epoch" -cf $rawArchiveMsys -C $stageRootMsys $PkgName
    Assert-ExitZero 'tar 归档'

    $modeMap = @{ "$PkgName/$AppName" = 493 }
    foreach ($f in $RequiredFiles) {
        $modeMap["$PkgName/$f"] = 420
    }
    Write-GzipTarWithModes -TarFile $RawArchive -GzipFile $Archive -ModesByPath $modeMap
    Remove-Item -LiteralPath $RawArchive -Force
    Write-Info "使用 GNU tar 确定性归档，并修正权限位后压缩（mtime=$Epoch）"

    $listText = (& $script:Tar -tzf $archiveMsys 2>$null | Out-String -Width 4096)
    Assert-ExitZero '读取归档清单'
    $entries = @($listText -split "`r?`n" | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
    $expected = @("$PkgName/$AppName") + @($RequiredFiles | ForEach-Object { "$PkgName/$_" })
    foreach ($entry in $expected) {
        if ($entries -notcontains $entry) {
            Fail "归档缺少 $entry"
        }
    }
    $unexpected = @($entries | Where-Object { $_ -match '(^|/)(dist|\.git|\.codebuddy|\.idea)(/|$)' })
    if ($unexpected.Count -gt 0) {
        Fail "归档包含不应发布的目录：$($unexpected -join ', ')"
    }

    $verboseText = (& $script:Tar -tvzf $archiveMsys 2>$null | Out-String -Width 4096)
    Assert-ExitZero '读取归档权限'
    $binPattern = '\s' + [regex]::Escape("$PkgName/$AppName") + '$'
    $binLine = @($verboseText -split "`r?`n" | Where-Object { $_ -match $binPattern } | Select-Object -First 1)
    if ($binLine.Count -eq 0 -or $binLine[0] -notmatch '^-rwxr-xr-x') {
        Fail "归档中的 $AppName 缺少可执行权限"
    }

    Write-Step '生成校验和'
    $archiveHash = (Get-FileHash -LiteralPath $Archive -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText(
        $Checksums,
        "$archiveHash  $([IO.Path]::GetFileName($Archive))`n",
        (New-Object Text.ASCIIEncoding)
    )
    Write-Info $Checksums

    Write-Step '运行时验证'
    Write-Info "宿主为 Windows，目标为 $Goos/$Goarch，已跳过运行时验证"

    if (-not $KeepStaging) {
        Remove-Item -LiteralPath $StageRoot -Recurse -Force
    }

    $archiveItem = Get-Item -LiteralPath $Archive
    Write-Step '完成'
    Write-Info "产物：$($archiveItem.FullName)（$($archiveItem.Length) 字节）"
    Write-Info "SHA-256：$archiveHash"
    Write-Info "校验：Get-FileHash -Algorithm SHA256 '$($archiveItem.FullName)'"
    Write-Info "解包：tar -xzf $($archiveItem.Name) && cd $PkgName && sudo ./bond-tool"
    if ($KeepStaging) {
        Write-Info "已保留 staging：$Stage"
    }
    Write-Host ''
} catch {
    [Console]::Error.WriteLine("错误：$($_.Exception.Message)")
    exit 1
} finally {
    if ($pushed) {
        Pop-Location
    }
    $env:PATH = $oldPath
}
