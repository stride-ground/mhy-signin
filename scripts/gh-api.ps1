param(
  [Parameter(Mandatory=$true)][string]$Method,
  [Parameter(Mandatory=$true)][string]$Uri,
  [string]$BodyJson = $null
)
# token from Windows Credential Manager (github-yjp), memory only; body sent as UTF-8 bytes.
$src = @"
using System;
using System.Runtime.InteropServices;
public static class CredMan {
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
$token = [CredMan]::ReadPassword("github-yjp")
if (-not $token) { Write-Error "credential github-yjp not found"; exit 1 }
$headers = @{
  "Authorization" = "Bearer $token"
  "Accept" = "application/vnd.github+json"
  "User-Agent" = "mhy-signin-release"
  "X-GitHub-Api-Version" = "2022-11-28"
}
if ($BodyJson) {
  $bytes = [System.Text.Encoding]::UTF8.GetBytes($BodyJson)
  $resp = Invoke-RestMethod -Method $Method -Uri $Uri -Headers $headers -Body $bytes -ContentType "application/json; charset=utf-8"
} else {
  $resp = Invoke-RestMethod -Method $Method -Uri $Uri -Headers $headers
}
$resp | ConvertTo-Json -Depth 12 -Compress
