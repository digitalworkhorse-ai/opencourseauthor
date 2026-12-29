; Installer for one user, without administrator rights. The program must be
; able to replace itself for updates, so it does not go to "Program Files".
Unicode true
!include MUI2.nsh
!include x64.nsh
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\OpenCourseAuthor"
!define WEBVIEW "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "OpenCourseAuthor"
OutFile "..\dist\${TARGET}"
InstallDir "$LOCALAPPDATA\Programs\OpenCourseAuthor"
RequestExecutionLevel user
SetCompressor /SOLID lzma
!define MUI_ICON icon.ico
!define MUI_UNICON icon.ico
!define MUI_FINISHPAGE_RUN "$INSTDIR\OpenCourseAuthor.exe"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE English
!insertmacro MUI_LANGUAGE German
!insertmacro MUI_LANGUAGE French
!insertmacro MUI_LANGUAGE Spanish
!insertmacro MUI_LANGUAGE Italian
LangString WebView ${LANG_ENGLISH} "OpenCourseAuthor needs Microsoft Edge WebView2, which is missing on this computer. Open the download page of Microsoft?"
LangString WebView ${LANG_GERMAN} "OpenCourseAuthor braucht Microsoft Edge WebView2, das auf diesem Computer fehlt. Den Download von Microsoft öffnen?"
LangString WebView ${LANG_FRENCH} "OpenCourseAuthor a besoin de Microsoft Edge WebView2, absent de cet ordinateur. Ouvrir le téléchargement de Microsoft ?"
LangString WebView ${LANG_SPANISH} "OpenCourseAuthor necesita Microsoft Edge WebView2, que falta en este equipo. ¿Abrir la descarga de Microsoft?"
LangString WebView ${LANG_ITALIAN} "OpenCourseAuthor richiede Microsoft Edge WebView2, che manca su questo computer. Aprire il download di Microsoft?"
LangString Running ${LANG_ENGLISH} "Please close OpenCourseAuthor and try again."
LangString Running ${LANG_GERMAN} "Bitte schließe OpenCourseAuthor und versuche es noch einmal."
LangString Running ${LANG_FRENCH} "Ferme OpenCourseAuthor et réessaie."
LangString Running ${LANG_SPANISH} "Cierra OpenCourseAuthor e inténtalo de nuevo."
LangString Running ${LANG_ITALIAN} "Chiudi OpenCourseAuthor e riprova."

Section
	SetOutPath "$INSTDIR"
	; A running program cannot be deleted, and nobody should lose work.
retry:
	ClearErrors
	Delete "$INSTDIR\OpenCourseAuthor.exe"
	IfErrors 0 free
	MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(Running)" /SD IDCANCEL IDRETRY retry
	Abort
free:
	File "/oname=OpenCourseAuthor.exe" "..\dist\${PROGRAM}"
	File "/oname=LICENSE.txt" "..\LICENSE"
	File "/oname=H5P-LICENSE.txt" "..\third_party\h5p\core\LICENSE.txt"
	File "/oname=THIRD-PARTY.md" "..\docs\THIRD-PARTY.md"
	CreateShortcut "$SMPROGRAMS\OpenCourseAuthor.lnk" "$INSTDIR\OpenCourseAuthor.exe"
	WriteUninstaller "$INSTDIR\uninstall.exe"
	WriteRegStr HKCU "${KEY}" DisplayName "OpenCourseAuthor"
	WriteRegStr HKCU "${KEY}" DisplayIcon "$INSTDIR\OpenCourseAuthor.exe"
	WriteRegStr HKCU "${KEY}" Publisher "Digital Workhorse UG (haftungsbeschränkt)"
	WriteRegStr HKCU "${KEY}" UninstallString '"$INSTDIR\uninstall.exe"'
	WriteRegStr HKCU "${KEY}" QuietUninstallString '"$INSTDIR\uninstall.exe" /S'
	WriteRegDWORD HKCU "${KEY}" NoModify 1
	WriteRegDWORD HKCU "${KEY}" NoRepair 1

	; Part of Windows 11 and of most Windows 10 computers.
	SetRegView 32
	ReadRegStr $0 HKLM "SOFTWARE\${WEBVIEW}" pv
	SetRegView lastused
	StrCmp $0 "" 0 done
	ReadRegStr $0 HKCU "Software\${WEBVIEW}" pv
	StrCmp $0 "" 0 done
	MessageBox MB_YESNO|MB_ICONINFORMATION "$(WebView)" /SD IDNO IDNO done
	ExecShell open "https://go.microsoft.com/fwlink/p/?LinkId=2124703"
done:
SectionEnd

; Settings and designs of the user stay.
Section Uninstall
	Delete "$INSTDIR\OpenCourseAuthor.exe"
	Delete "$INSTDIR\LICENSE.txt"
	Delete "$INSTDIR\H5P-LICENSE.txt"
	Delete "$INSTDIR\THIRD-PARTY.md"
	Delete "$INSTDIR\uninstall.exe"
	RMDir "$INSTDIR"
	Delete "$SMPROGRAMS\OpenCourseAuthor.lnk"
	DeleteRegKey HKCU "${KEY}"
SectionEnd
