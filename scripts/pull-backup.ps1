# Run on the PC, about once a week. Copies the Pi's newest backup into Folder and keeps only the
# newest 3 copies there:
#   powershell -ExecutionPolicy Bypass -File scripts\pull-backup.ps1 <user>@<pi>
param(
    [Parameter(Mandatory = $true)][string]$From,
    # Outside the repository, so the data cannot end up in git.
    [string]$Folder = (Join-Path $HOME 'jobtrace-backups')
)
$ErrorActionPreference = 'Stop'

$names = ssh $From 'ls jobtrace-backups/jobtrace-*.dump'
if ($LASTEXITCODE -ne 0) { throw 'Could not list the backups on the Pi. Nothing was changed.' }
# The date is in the name, so the last name is the newest backup.
$newest = Split-Path -Leaf ($names | Sort-Object | Select-Object -Last 1)

New-Item -ItemType Directory -Force $Folder | Out-Null
# Temporary name first, so a half-copied file is never counted as one of the 3.
$partial = Join-Path $Folder "$newest.partial"
scp "${From}:jobtrace-backups/$newest" $partial
if ($LASTEXITCODE -ne 0) {
    Remove-Item $partial -ErrorAction SilentlyContinue
    throw 'Could not copy the backup. The copies already here were kept.'
}
Move-Item -Force $partial (Join-Path $Folder $newest)

Get-ChildItem $Folder -Filter 'jobtrace-*.dump' | Sort-Object Name -Descending |
    Select-Object -Skip 3 | Remove-Item

Write-Host "Copied $newest to $Folder"
