; ipaVault Windows Installer (NSIS Unicode, per-user install, no admin required)
Unicode True

!include "MUI2.nsh"
!include "FileFunc.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "1.0.0"
!endif

!define APP_NAME "ipaVault"
!define APP_EXE "ipaVault.exe"
!define APP_PUBLISHER "Anira-Dev"
!define APP_URL "https://github.com/Anira-Dev/ipaVault"
!define UNINSTALL_REG_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\ipaVault"
!define IPA_EXT_REG_KEY "Software\Classes\.ipa"
!define IPA_PROG_ID "ipaVault.ipa"
!define IPA_PROG_REG_KEY "Software\Classes\ipaVault.ipa"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "..\bin\ipaVault-setup-windows-amd64.exe"
InstallDir "$LOCALAPPDATA\Programs\ipaVault"
InstallDirRegKey HKCU "${UNINSTALL_REG_KEY}" "InstallLocation"
RequestExecutionLevel user
SetCompressor /SOLID lzma

!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

LangString NAME_SecCore ${LANG_SIMPCHINESE} "ipaVault 主程序（必需）"
LangString NAME_SecCore ${LANG_ENGLISH} "ipaVault Application (Required)"
LangString DESC_SecCore ${LANG_SIMPCHINESE} "安装 ipaVault 主程序、内置运行库、开始菜单快捷方式及 .ipa 文件关联。"
LangString DESC_SecCore ${LANG_ENGLISH} "Install ipaVault, bundled runtime library, Start Menu shortcuts, and .ipa file association."

LangString NAME_SecDesktop ${LANG_SIMPCHINESE} "创建桌面快捷方式"
LangString NAME_SecDesktop ${LANG_ENGLISH} "Create Desktop Shortcut"
LangString DESC_SecDesktop ${LANG_SIMPCHINESE} "在桌面添加 ipaVault 快捷方式图标。"
LangString DESC_SecDesktop ${LANG_ENGLISH} "Add an ipaVault shortcut icon to your Desktop."

Section "$(NAME_SecCore)" SEC_CORE
  SectionIn RO

  ; Gracefully close any running instance before upgrading
  nsExec::ExecToStack 'taskkill /F /IM "${APP_EXE}"'
  Pop $0
  Pop $1
  nsExec::ExecToStack 'taskkill /F /IM "ipatool-gui.exe"'
  Pop $0
  Pop $1
  Sleep 400

  SetOutPath "$INSTDIR"
  File "..\bin\${APP_EXE}"
  File "..\bin\libunicorn.dll.gz"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Start Menu shortcuts
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk" "$INSTDIR\Uninstall.exe"

  ; Add/Remove Programs metadata
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "Publisher" "${APP_PUBLISHER}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "URLInfoAbout" "${APP_URL}"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "DisplayIcon" "$INSTDIR\${APP_EXE},0"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_REG_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "NoRepair" 1

  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINSTALL_REG_KEY}" "EstimatedSize" "$0"

  ; Per-user .ipa file association (no admin required)
  WriteRegStr HKCU "${IPA_EXT_REG_KEY}" "" "${IPA_PROG_ID}"
  WriteRegStr HKCU "${IPA_EXT_REG_KEY}\OpenWithProgids" "${IPA_PROG_ID}" ""
  WriteRegStr HKCU "${IPA_PROG_REG_KEY}" "" "iOS App Package (.ipa)"
  WriteRegStr HKCU "${IPA_PROG_REG_KEY}\DefaultIcon" "" '"$INSTDIR\${APP_EXE}",0'
  WriteRegStr HKCU "${IPA_PROG_REG_KEY}\shell\open\command" "" '"$INSTDIR\${APP_EXE}" "%1"'
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd

Section "$(NAME_SecDesktop)" SEC_DESKTOP
  CreateShortcut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}" "" "$INSTDIR\${APP_EXE}" 0
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_CORE} $(DESC_SecCore)
  !insertmacro MUI_DESCRIPTION_TEXT ${SEC_DESKTOP} $(DESC_SecDesktop)
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  nsExec::ExecToStack 'taskkill /F /IM "${APP_EXE}"'
  Pop $0
  Pop $1
  Sleep 400

  ; Clean up .ipa file association if it still points to ipaVault
  ReadRegStr $0 HKCU "${IPA_EXT_REG_KEY}" ""
  StrCmp $0 "${IPA_PROG_ID}" 0 +2
    DeleteRegValue HKCU "${IPA_EXT_REG_KEY}" ""
  DeleteRegValue HKCU "${IPA_EXT_REG_KEY}\OpenWithProgids" "${IPA_PROG_ID}"
  DeleteRegKey HKCU "${IPA_PROG_REG_KEY}"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'

  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\Uninstall ${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\libunicorn.dll.gz"
  Delete "$INSTDIR\libunicorn.dll"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKCU "${UNINSTALL_REG_KEY}"
SectionEnd
