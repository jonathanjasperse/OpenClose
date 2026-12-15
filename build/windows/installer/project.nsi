Unicode true

####
## OpenClose installer (NSIS). Built by `wails build -nsis` (VS Code: Ctrl+Shift+B).
##
## - Installs for the current user (no admin prompt) into
##   %LOCALAPPDATA%\Programs\OpenClose
## - Bundles everything the app needs: the app itself, the llama.cpp AI engine
##   and the private web search service (build\deps\windows-amd64, prepared by
##   scripts\fetch-deps.ps1), and installs Microsoft WebView2 and the Microsoft
##   Visual C++ Runtime if they're missing (official Microsoft installers).
## - Uses build\windows\icon.ico (generated from branding\icon.png).
####
!define REQUEST_EXECUTION_LEVEL "user"
!define WAILS_INSTALL_SCOPE "user"
!define INFO_PRODUCTNAME "OpenClose"
!define PRODUCT_EXECUTABLE "OpenClose.exe"
!define UNINST_KEY_NAME "JonathanJasperse.OpenClose"

!include "wails_tools.nsh"

# The version information for these must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true

!include "MUI.nsh"
!include "LogicLib.nsh"
!include "FileFunc.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Welcome to OpenClose"
!define MUI_WELCOMEPAGE_TEXT "OpenClose is an AI assistant that runs on your computer.$\r$\n$\r$\nThis will install OpenClose and everything it needs. After it opens, you'll pick an AI model to download (we recommend one for your computer).$\r$\n$\r$\nClick Next to continue."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "Start OpenClose now"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\..\EULA.txt"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

## To sign the installer and uninstaller, uncomment and point at your signtool:
#!uninstfinalize 'signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /a "%1"'
#!finalize 'signtool sign /fd sha256 /tr http://timestamp.digicert.com /td sha256 /a "%1"'

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
ShowInstDetails nevershow
ShowUninstDetails nevershow

Function .onInit
    !insertmacro wails.checkArchitecture
FunctionEnd

# Close a running copy so its files can be replaced.
!macro CloseApp
    nsExec::Exec 'taskkill /IM "${PRODUCT_EXECUTABLE}" /F'
    Pop $0
    # Only wait for files to be released if a copy was actually running
    # (taskkill returns 0 when it closed something).
    ${If} $0 == 0
        Sleep 800
    ${EndIf}
!macroend

## Microsoft Visual C++ Runtime: the AI engine (llama.cpp) needs it.
## We ship Microsoft's official, signed installer (fetched and signature-checked
## by scripts\fetch-deps.ps1) and run it only when this PC's runtime is missing
## or older than the bundled one. It is a shared system component, so the
## uninstaller leaves it in place.
!define VCREDIST "..\..\redist\vc_redist.x64.exe"
!define VCKEY "SOFTWARE\Microsoft\VisualStudio\14.0\VC\Runtimes\x64"
Var VCOk

# Sets $VCOk to 1 when the installed runtime is at least the bundled version.
Function CheckVCRuntime
    StrCpy $VCOk 0
    SetRegView 64
    ReadRegDWORD $0 HKLM "${VCKEY}" "Installed"
    ReadRegDWORD $1 HKLM "${VCKEY}" "Major"
    ReadRegDWORD $2 HKLM "${VCKEY}" "Minor"
    ReadRegDWORD $3 HKLM "${VCKEY}" "Bld"
    GetDLLVersionLocal "${VCREDIST}" $R0 $R1
    IntOp $R2 $R0 >>> 16     ; major (unsigned shift: builds can exceed 32767)
    IntOp $R3 $R0 & 0xFFFF   ; minor
    IntOp $R4 $R1 >>> 16     ; build
    ${If} $0 = 1
        ${If} $1 > $R2
            StrCpy $VCOk 1
        ${ElseIf} $1 = $R2
            ${If} $2 > $R3
                StrCpy $VCOk 1
            ${ElseIf} $2 = $R3
            ${AndIf} $3 >= $R4
                StrCpy $VCOk 1
            ${EndIf}
        ${EndIf}
    ${EndIf}
FunctionEnd

Function InstallVCRuntime
    Call CheckVCRuntime
    ${If} $VCOk = 1
        Return
    ${EndIf}
    SetDetailsPrint both
    DetailPrint "Installing Microsoft Visual C++ Runtime (needed by the AI engine)..."
    SetDetailsPrint listonly
    InitPluginsDir
    SetOutPath "$PLUGINSDIR\vcredist"
    File "${VCREDIST}"
    # Installing it needs administrator rights, so Windows asks once.
    ExecShellWait "runas" "$PLUGINSDIR\vcredist\vc_redist.x64.exe" "/install /quiet /norestart"
    SetOutPath $INSTDIR
    Call CheckVCRuntime
    ${If} $VCOk != 1
        IfSilent +2
        MessageBox MB_OK|MB_ICONEXCLAMATION "OpenClose's engine needs the Microsoft Visual C++ Runtime, but it couldn't be installed (Windows needs your permission to install it).$\r$\n$\r$\nOpenClose is installed. Before chatting, install the runtime from:$\r$\nhttps://aka.ms/vc14/vc_redist.x64.exe"
    ${EndIf}
FunctionEnd

Section
    !insertmacro wails.setShellContext
    !insertmacro CloseApp

    !insertmacro wails.webview2runtime
    Call InstallVCRuntime

    SetOutPath $INSTDIR
    !insertmacro wails.files

    # Bundled engines: llama.cpp (AI) and SearXNG (private web search).
    # On an upgrade, move the old engine folder aside and delete it in the
    # background instead of waiting ~2 s for 8,000 files to be removed.
    ${If} ${FileExists} "$INSTDIR\resources\*.*"
        Rename "$INSTDIR\resources" "$INSTDIR\resources.old"
        ${If} ${FileExists} "$INSTDIR\resources\*.*"
            RMDir /r "$INSTDIR\resources" ; rename failed (file in use): delete in place
        ${Else}
            ExecShell "open" "$SYSDIR\cmd.exe" '/c rd /s /q "$INSTDIR\resources.old"' SW_HIDE
        ${EndIf}
    ${EndIf}
    SetDetailsPrint both
    DetailPrint "Installing the AI engine and web search..."
    # One log line per file (8,000+) doubled the unpacking time; skip them.
    SetDetailsPrint none
    SetOutPath "$INSTDIR\resources"
    # pip is only needed while building, not by the app.
    File /r /x "pip" /x "pip-*.dist-info" "..\..\deps\windows-amd64\*.*"
    SetDetailsPrint both
    SetOutPath $INSTDIR

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols

    !insertmacro wails.writeUninstaller
SectionEnd

Section "uninstall"
    !insertmacro wails.setShellContext
    !insertmacro CloseApp

    RMDir /r "$AppData\${PRODUCT_EXECUTABLE}" # WebView2 data
    RMDir /r $INSTDIR

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller

    # Chats, files and downloaded AI models live in %LOCALAPPDATA%\OpenClose.
    # Keep them unless the user says otherwise (models can be many GB).
    IfSilent done
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your chats, files and downloaded AI models?$\r$\n$\r$\nChoose No to keep them for next time." IDNO done
    RMDir /r "$LOCALAPPDATA\${INFO_PRODUCTNAME}"
    done:
SectionEnd
