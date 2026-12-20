; DVR Viewer installer for Windows (NSIS). Built by desktop/build/build-windows.sh:
;   makensis -DVERSION=1.1 -DBUILD=5 -DEXE=path\DVRViewer.exe -DOUTFILE=... installer.nsi
Unicode true
!include "MUI2.nsh"
!include "x64.nsh"

!ifndef VERSION
  !define VERSION "0.0"
!endif
!ifndef BUILD
  !define BUILD "0"
!endif
!ifndef NUMVER
  !define NUMVER "0.0.0"
!endif
!define APPNAME "DVR Viewer"
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\DVRViewer"
!define WEBVIEW2KEY "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "${APPNAME}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\${APPNAME}"
InstallDirRegKey HKLM "${UNINSTKEY}" "InstallLocation"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
BrandingText "${APPNAME} ${VERSION}"
VIProductVersion "${NUMVER}.${BUILD}"
VIAddVersionKey "ProductName" "${APPNAME}"
VIAddVersionKey "FileDescription" "${APPNAME} installer"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${NUMVER}.${BUILD}"
VIAddVersionKey "LegalCopyright" "DVR Viewer"

!define MUI_ICON "icon.ico"
!define MUI_UNICON "icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TEXT "$(WelcomeText)"
!define MUI_FINISHPAGE_SHOWREADME "$INSTDIR\README.txt"
!define MUI_FINISHPAGE_SHOWREADME_TEXT "$(ShowReadme)"
!define MUI_FINISHPAGE_SHOWREADME_NOTCHECKED

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
; The installer appears in the language of Windows when it is one of these (English otherwise).
!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "Spanish"
!insertmacro MUI_LANGUAGE "French"
!insertmacro MUI_LANGUAGE "German"
!insertmacro MUI_LANGUAGE "PortugueseBR"
!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "TradChinese"
!insertmacro MUI_LANGUAGE "Japanese"
!insertmacro MUI_LANGUAGE "Russian"

LangString WelcomeText ${LANG_ENGLISH} "This installs ${APPNAME} ${VERSION}, which plays the recordings on a Teswell vehicle DVR's SD card.$\r$\n$\r$\nIt only reads the card - nothing on the card is ever changed."
LangString ShowReadme ${LANG_ENGLISH} "Show the read-me"
LangString Needs64 ${LANG_ENGLISH} "${APPNAME} needs 64-bit Windows 10 or 11."
LangString NeedsWebView2 ${LANG_ENGLISH} "DVR Viewer needs the Microsoft Edge WebView2 Runtime, which isn't installed on this PC.$\r$\n$\r$\nOpen Microsoft's download page now? (Choose the 'Evergreen Bootstrapper'.)"
LangString SecDesktopName ${LANG_ENGLISH} "Desktop shortcut"

LangString WelcomeText ${LANG_SPANISH} "Esto instala ${APPNAME} ${VERSION}, que reproduce las grabaciones de la tarjeta SD de un DVR de vehículo Teswell.$\r$\n$\r$\nSolo lee la tarjeta: nunca cambia nada en ella."
LangString ShowReadme ${LANG_SPANISH} "Mostrar el léame (en inglés)"
LangString Needs64 ${LANG_SPANISH} "${APPNAME} necesita Windows 10 u 11 de 64 bits."
LangString NeedsWebView2 ${LANG_SPANISH} "DVR Viewer necesita Microsoft Edge WebView2 Runtime, que no está instalado en este equipo.$\r$\n$\r$\n¿Abrir ahora la página de descarga de Microsoft? (Elige «Evergreen Bootstrapper».)"
LangString SecDesktopName ${LANG_SPANISH} "Acceso directo en el escritorio"

LangString WelcomeText ${LANG_FRENCH} "Ceci installe ${APPNAME} ${VERSION}, qui lit les enregistrements de la carte SD d'un DVR de véhicule Teswell.$\r$\n$\r$\nLa carte est seulement lue : rien n'y est jamais modifié."
LangString ShowReadme ${LANG_FRENCH} "Afficher le fichier lisez-moi (en anglais)"
LangString Needs64 ${LANG_FRENCH} "${APPNAME} nécessite Windows 10 ou 11 64 bits."
LangString NeedsWebView2 ${LANG_FRENCH} "DVR Viewer nécessite Microsoft Edge WebView2 Runtime, qui n'est pas installé sur ce PC.$\r$\n$\r$\nOuvrir maintenant la page de téléchargement de Microsoft ? (Choisissez « Evergreen Bootstrapper ».)"
LangString SecDesktopName ${LANG_FRENCH} "Raccourci sur le Bureau"

LangString WelcomeText ${LANG_GERMAN} "Hiermit wird ${APPNAME} ${VERSION} installiert, das die Aufnahmen auf der SD-Karte eines Teswell-Fahrzeug-DVR abspielt.$\r$\n$\r$\nDie Karte wird nur gelesen – auf ihr wird nie etwas verändert."
LangString ShowReadme ${LANG_GERMAN} "Liesmich anzeigen (Englisch)"
LangString Needs64 ${LANG_GERMAN} "${APPNAME} benötigt Windows 10 oder 11 (64 Bit)."
LangString NeedsWebView2 ${LANG_GERMAN} "DVR Viewer benötigt die Microsoft Edge WebView2 Runtime, die auf diesem PC nicht installiert ist.$\r$\n$\r$\nDie Download-Seite von Microsoft jetzt öffnen? (Wählen Sie „Evergreen Bootstrapper“.)"
LangString SecDesktopName ${LANG_GERMAN} "Verknüpfung auf dem Desktop"

LangString WelcomeText ${LANG_PORTUGUESEBR} "Isto instala o ${APPNAME} ${VERSION}, que reproduz as gravações do cartão SD de um DVR veicular Teswell.$\r$\n$\r$\nEle só lê o cartão: nada no cartão é alterado."
LangString ShowReadme ${LANG_PORTUGUESEBR} "Mostrar o leia-me (em inglês)"
LangString Needs64 ${LANG_PORTUGUESEBR} "O ${APPNAME} precisa do Windows 10 ou 11 de 64 bits."
LangString NeedsWebView2 ${LANG_PORTUGUESEBR} "O DVR Viewer precisa do Microsoft Edge WebView2 Runtime, que não está instalado neste PC.$\r$\n$\r$\nAbrir agora a página de download da Microsoft? (Escolha “Evergreen Bootstrapper”.)"
LangString SecDesktopName ${LANG_PORTUGUESEBR} "Atalho na área de trabalho"

LangString WelcomeText ${LANG_SIMPCHINESE} "这将安装 ${APPNAME} ${VERSION}，用于播放 Teswell 车载 DVR SD 卡上的录像。$\r$\n$\r$\n它只读取存储卡，绝不会更改卡上的任何内容。"
LangString ShowReadme ${LANG_SIMPCHINESE} "显示自述文件（英文）"
LangString Needs64 ${LANG_SIMPCHINESE} "${APPNAME} 需要 64 位 Windows 10 或 11。"
LangString NeedsWebView2 ${LANG_SIMPCHINESE} "DVR Viewer 需要 Microsoft Edge WebView2 Runtime，但此电脑上未安装。$\r$\n$\r$\n现在打开 Microsoft 的下载页面吗？（请选择“Evergreen Bootstrapper”。）"
LangString SecDesktopName ${LANG_SIMPCHINESE} "桌面快捷方式"

LangString WelcomeText ${LANG_TRADCHINESE} "這將安裝 ${APPNAME} ${VERSION}，用來播放 Teswell 車用 DVR SD 卡上的錄影。$\r$\n$\r$\n它只會讀取記憶卡，絕不會變更卡上的任何內容。"
LangString ShowReadme ${LANG_TRADCHINESE} "顯示讀我檔案（英文）"
LangString Needs64 ${LANG_TRADCHINESE} "${APPNAME} 需要 64 位元 Windows 10 或 11。"
LangString NeedsWebView2 ${LANG_TRADCHINESE} "DVR Viewer 需要 Microsoft Edge WebView2 Runtime，但這台電腦上沒有安裝。$\r$\n$\r$\n要現在開啟 Microsoft 的下載頁面嗎？（請選擇「Evergreen Bootstrapper」。）"
LangString SecDesktopName ${LANG_TRADCHINESE} "桌面捷徑"

LangString WelcomeText ${LANG_JAPANESE} "${APPNAME} ${VERSION} をインストールします。Teswell 車載 DVR の SD カードの録画を再生するアプリです。$\r$\n$\r$\nカードは読み込むだけで、カードの内容は一切変更しません。"
LangString ShowReadme ${LANG_JAPANESE} "README を表示（英語）"
LangString Needs64 ${LANG_JAPANESE} "${APPNAME} には 64 ビット版の Windows 10 または 11 が必要です。"
LangString NeedsWebView2 ${LANG_JAPANESE} "DVR Viewer には Microsoft Edge WebView2 Runtime が必要ですが、この PC にはインストールされていません。$\r$\n$\r$\nMicrosoft のダウンロードページを今すぐ開きますか？（「Evergreen Bootstrapper」を選んでください。）"
LangString SecDesktopName ${LANG_JAPANESE} "デスクトップのショートカット"
LangString WelcomeText ${LANG_RUSSIAN} "Будет установлен ${APPNAME} ${VERSION} — приложение для просмотра записей с SD-карт автомобильных видеорегистраторов Teswell.$\r$\n$\r$\nОно только читает карту и ничего на ней не меняет."
LangString ShowReadme ${LANG_RUSSIAN} "Показать README (на английском)"
LangString Needs64 ${LANG_RUSSIAN} "Для ${APPNAME} нужна 64-разрядная Windows 10 или 11."
LangString NeedsWebView2 ${LANG_RUSSIAN} "Для DVR Viewer нужна среда Microsoft Edge WebView2 Runtime, но на этом компьютере она не установлена.$\r$\n$\r$\nОткрыть страницу загрузки Microsoft? (Выберите «Evergreen Bootstrapper».)"
LangString SecDesktopName ${LANG_RUSSIAN} "Ярлык на рабочем столе"

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "$(Needs64)"
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd

Section "${APPNAME}" SecApp
  SectionIn RO
  ; Close a running copy so its file can be replaced.
  nsExec::Exec 'taskkill /IM DVRViewer.exe /F'
  SetOutPath "$INSTDIR"
  File "/oname=DVRViewer.exe" "${EXE}"
  File "README.txt"
  File "/oname=THIRD-PARTY-NOTICES.txt" "${NOTICES}"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  SetShellVarContext all
  CreateShortcut "$SMPROGRAMS\${APPNAME}.lnk" "$INSTDIR\DVRViewer.exe"

  WriteRegStr HKLM "${UNINSTKEY}" "DisplayName" "${APPNAME}"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTKEY}" "Publisher" "DVR Viewer"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\DVRViewer.exe"
  WriteRegStr HKLM "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINSTKEY}" "URLInfoAbout" "https://github.com/dlfarl2/DVR-Viewer"
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoRepair" 1
  WriteRegDWORD HKLM "${UNINSTKEY}" "EstimatedSize" 20000

  ; The window uses Microsoft Edge WebView2, included in Windows 11 and up-to-date
  ; Windows 10. Point to the download if it's missing.
  ReadRegStr $0 HKLM "${WEBVIEW2KEY}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    MessageBox MB_YESNO|MB_ICONINFORMATION "$(NeedsWebView2)" IDNO +2
      ExecShell "open" "https://developer.microsoft.com/microsoft-edge/webview2/"
  ${EndIf}
SectionEnd

Section "$(SecDesktopName)" SecDesktop
  SetShellVarContext all
  ; Silent installs are updates: keep the shortcut only if it was there before.
  ${If} ${Silent}
    IfFileExists "$DESKTOP\${APPNAME}.lnk" +2 0
      Return
  ${EndIf}
  CreateShortcut "$DESKTOP\${APPNAME}.lnk" "$INSTDIR\DVRViewer.exe"
SectionEnd

Section "Uninstall"
  SetRegView 64
  nsExec::Exec 'taskkill /IM DVRViewer.exe /F'
  SetShellVarContext all
  Delete "$SMPROGRAMS\${APPNAME}.lnk"
  Delete "$DESKTOP\${APPNAME}.lnk"
  Delete "$INSTDIR\DVRViewer.exe"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKLM "${UNINSTKEY}"
SectionEnd
