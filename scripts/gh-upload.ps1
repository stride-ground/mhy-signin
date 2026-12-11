param(
  [Parameter(Mandatory=$true)][string]$UploadUrl,
  [Parameter(Mandatory=$true)][string]$FilePath
)
# binary upload helper; token from Credential Manager, memory only.
$src = @"
using System;
using System.Runtime.InteropServices;
public static class CredMan2 {
  [StructLayout(LayoutKind.Sequential, CharSet=CharSet.Unicode)]
  public struct CREDENTIAL {
    public uint Flags; public uint Type; public string TargetName; public string Comment;
    public System.Runtime.InteropServices.ComTypes.FILETIME LastWritten;
    public uint CredentialBlobSize; public IntPtr CredentialBlob;
    public uint Persist; public uint AttributeCount; public IntPtr Attributes;
    public string TargetAlias; public string UserName;
  }
  [DllImport("advapi32.dll", EntryPoint="CredReadW", CharSet=CharSet.Unicode, SetLastError=true)]
  public static extern bool CredRead(string target, uint type, uint reserved, out IntPtr cred);
  [DllImport("advapi32.dll", SetLastError=true)]
  public static extern bool CredFree(IntPtr cred);
  public static string ReadPassword(string target) {
    IntPtr ptr;
    if (!CredRead(target, 1, 0, out ptr)) return null;
    CREDENTIAL c = (CREDENTIAL)Marshal.PtrToStructure(ptr, typeof(CREDENTIAL));
    string pwd = Marshal.PtrToStringUni(c.CredentialBlob, (int)(c.CredentialBlobSize/2));
    CredFree(ptr);
    return pwd;
  }
}
"@
Add-Type -TypeDefinition $src -Language CSharp
$token = [CredMan2]::ReadPassword("github-yjp")
if (-not $token) { Write-Error "credential github-yjp not found"; exit 1 }
$name = [System.IO.Path]::GetFileName($FilePath)
$uri = $UploadUrl -replace '\{\?name,label\}$', '' 
$uri = $uri + '?name=' + [uri]::EscapeDataString($name)
$bytes = [System.IO.File]::ReadAllBytes($FilePath)
$headers = @{
  "Authorization" = "Bearer $token"
  "Accept" = "application/vnd.github+json"
  "User-Agent" = "mhy-signin-release"
  "X-GitHub-Api-Version" = "2022-11-28"
}
$ct = "application/octet-stream"
if ($name.EndsWith(".tar.gz")) { $ct = "application/gzip" }
elseif ($name.EndsWith(".json")) { $ct = "application/json" }
elseif ($name.EndsWith(".txt") -or $name.EndsWith(".sha256")) { $ct = "text/plain" }
$resp = Invoke-RestMethod -Method POST -Uri $uri -Headers $headers -Body $bytes -ContentType $ct
Write-Output ("uploaded=" + $resp.name + " size=" + $resp.size)
