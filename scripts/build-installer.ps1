#Requires -Version 5.1
<#
.SYNOPSIS
    一键打包 FluentInstall 安装程序（NSIS）。
.DESCRIPTION
    检查依赖后调用 wails3 task windows:package 生成生产模式安装包。
    输出位置：bin/FluentInstall-<version>-<arch>-installer.exe
#>
[CmdletBinding()]
param(
    [ValidateSet("machine", "user")]
    [string]$InstallScope = "machine",

    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64"
)

$ErrorActionPreference = "Stop"

function Test-CommandInPath {
    param([string]$Name)
    return [bool](Get-Command $Name -ErrorAction SilentlyContinue)
}

function Read-ConfigVersion {
    param([string]$ConfigPath)
    if (-not (Test-Path $ConfigPath)) { return $null }
    $content = Get-Content -Raw $ConfigPath
    if ($content -match 'version:\s*"([^"]+)"') {
        return $Matches[1]
    }
    return $null
}

function Pause-Script {
    param([string]$Message = "按 Enter 键退出...")
    Write-Host $Message -ForegroundColor Cyan -NoNewline
    try {
        $null = Read-Host
    } catch {
        # 非交互式环境（如 CI），无需暂停
        Write-Host ""
    }
}

$exitCode = 0

try {
    Write-Host "==========================================" -ForegroundColor Cyan
    Write-Host "  FluentInstall 安装程序打包脚本" -ForegroundColor Cyan
    Write-Host "==========================================" -ForegroundColor Cyan

    # 检查依赖
    if (-not (Test-CommandInPath "wails3")) {
        throw "未找到 wails3 CLI。请先安装 Wails v3: https://v3.wails.io/docs/getting-started/installation/"
    }

    if (-not (Test-CommandInPath "makensis")) {
        throw "未找到 makensis。请安装 NSIS 并将安装目录加入 PATH。"
    }

    $scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Definition
    $projectRoot = Split-Path -Parent $scriptDir
    $binDir = Join-Path $projectRoot "bin"
    $configPath = Join-Path $projectRoot "build" "config.yml"

    $version = Read-ConfigVersion $configPath
    if ($version) {
        Write-Host "当前版本: $version" -ForegroundColor Green
    }

    Push-Location $projectRoot
    try {
        Write-Host "正在执行 wails3 task windows:package (INSTALL_SCOPE=$InstallScope, ARCH=$Arch) ..." -ForegroundColor Yellow
        $proc = Start-Process -FilePath "wails3" -ArgumentList "task", "windows:package", "INSTALL_SCOPE=$InstallScope", "ARCH=$Arch" -NoNewWindow -Wait -PassThru
        if ($proc.ExitCode -ne 0) {
            throw "wails3 task windows:package 退出码: $($proc.ExitCode)"
        }

        $installerName = "FluentInstall-$version-$Arch-installer.exe"
        $installerPath = Join-Path $binDir $installerName

        if (Test-Path $installerPath) {
            Write-Host "==========================================" -ForegroundColor Green
            Write-Host "  安装程序已生成:" -ForegroundColor Green
            Write-Host "  $installerPath" -ForegroundColor Green
            Write-Host "==========================================" -ForegroundColor Green
        } else {
            Write-Warning "未在预期路径找到安装程序: $installerPath"
            Write-Host "请检查 bin 目录中的实际输出文件名。" -ForegroundColor Yellow
        }
    } finally {
        Pop-Location
    }
} catch {
    $exitCode = 1
    Write-Host "==========================================" -ForegroundColor Red
    Write-Host "  打包失败" -ForegroundColor Red
    Write-Host "  $_" -ForegroundColor Red
    Write-Host "==========================================" -ForegroundColor Red
}

Pause-Script
exit $exitCode
