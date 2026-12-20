package main

// The app's own words outside its page: menus (including the ones the Mac adds), file
// dialog titles and the Windows updater's message. They follow the language the page uses
// (Settings → Language), which it reports at start and when changed; the last one is kept
// so the next start begins in it. The page itself is translated in dvr/web/i18n.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// English text → the other languages, in the order: es, fr, de, pt-BR, zh-Hans, zh-Hant, ja, ru.
var langOrder = []string{"es", "fr", "de", "pt-BR", "zh-Hans", "zh-Hant", "ja", "ru"}

var desktopText = map[string][8]string{
	// The app's menus
	"File":                  {"Archivo", "Fichier", "Ablage", "Arquivo", "文件", "檔案", "ファイル", "Файл"},
	"Open SD Card / Image…": {"Abrir tarjeta SD / imagen…", "Ouvrir une carte SD / image…", "SD-Karte / Abbild öffnen …", "Abrir cartão SD / imagem…", "打开 SD 卡 / 映像…", "開啟 SD 卡 / 映像檔…", "SD カード / イメージを開く…", "Открыть SD-карту / образ…"},
	"Quit":                  {"Salir", "Quitter", "Beenden", "Sair", "退出", "結束", "終了", "Выйти"},
	"Help":                  {"Ayuda", "Aide", "Hilfe", "Ajuda", "帮助", "輔助說明", "ヘルプ", "Справка"},
	"Keyboard Shortcuts":    {"Atajos de teclado", "Raccourcis clavier", "Tastaturkurzbefehle", "Atalhos de Teclado", "键盘快捷键", "鍵盤快速鍵", "キーボードショートカット", "Сочетания клавиш"},
	// The Mac's own menus, made by Wails (darwin/WailsMenu.m)
	"About DVR Viewer":      {"Acerca de DVR Viewer", "À propos de DVR Viewer", "Über DVR Viewer", "Sobre o DVR Viewer", "关于 DVR Viewer", "關於 DVR Viewer", "DVR Viewer について", "О программе DVR Viewer"},
	"Hide DVR Viewer":       {"Ocultar DVR Viewer", "Masquer DVR Viewer", "DVR Viewer ausblenden", "Ocultar DVR Viewer", "隐藏 DVR Viewer", "隱藏 DVR Viewer", "DVR Viewer を非表示", "Скрыть DVR Viewer"},
	"Hide Others":           {"Ocultar otros", "Masquer les autres", "Andere ausblenden", "Ocultar outros", "隐藏其他", "隱藏其他", "ほかを非表示", "Скрыть остальные"},
	"Show All":              {"Mostrar todo", "Tout afficher", "Alle einblenden", "Mostrar tudo", "全部显示", "顯示全部", "すべてを表示", "Показать все"},
	"Quit DVR Viewer":       {"Salir de DVR Viewer", "Quitter DVR Viewer", "DVR Viewer beenden", "Encerrar o DVR Viewer", "退出 DVR Viewer", "結束 DVR Viewer", "DVR Viewer を終了", "Завершить DVR Viewer"},
	"Edit":                  {"Edición", "Édition", "Bearbeiten", "Editar", "编辑", "編輯", "編集", "Правка"},
	"Undo":                  {"Deshacer", "Annuler", "Widerrufen", "Desfazer", "撤销", "還原", "取り消す", "Отменить"},
	"Redo":                  {"Rehacer", "Rétablir", "Wiederholen", "Refazer", "重做", "重做", "やり直す", "Повторить"},
	"Cut":                   {"Cortar", "Couper", "Ausschneiden", "Recortar", "剪切", "剪下", "カット", "Вырезать"},
	"Copy":                  {"Copiar", "Copier", "Kopieren", "Copiar", "拷贝", "拷貝", "コピー", "Скопировать"},
	"Paste":                 {"Pegar", "Coller", "Einsetzen", "Colar", "粘贴", "貼上", "ペースト", "Вставить"},
	"Paste and Match Style": {"Pegar con el mismo estilo", "Coller et adapter le style", "Einsetzen und Stil anpassen", "Colar e Manter Estilo", "粘贴并匹配样式", "貼上並符合樣式", "ペーストしてスタイルを合わせる", "Вставить и согласовать стиль"},
	"Delete":                {"Eliminar", "Supprimer", "Löschen", "Apagar", "删除", "刪除", "削除", "Удалить"},
	"Select All":            {"Seleccionar todo", "Tout sélectionner", "Alles auswählen", "Selecionar Tudo", "全选", "全選", "すべてを選択", "Выбрать все"},
	"Speech":                {"Voz", "Parole", "Sprachausgabe", "Fala", "语音", "語音", "音声読み上げ", "Речь"},
	"Start Speaking":        {"Iniciar locución", "Commencer la lecture", "Sprachausgabe starten", "Iniciar Fala", "开始朗读", "開始朗讀", "読み上げを開始", "Начать речь"},
	"Stop Speaking":         {"Detener locución", "Arrêter la lecture", "Sprachausgabe stoppen", "Parar Fala", "停止朗读", "停止朗讀", "読み上げを停止", "Остановить речь"},
	"Window":                {"Ventana", "Fenêtre", "Fenster", "Janela", "窗口", "視窗", "ウインドウ", "Окно"},
	"Minimize":              {"Minimizar", "Placer dans le Dock", "Im Dock ablegen", "Minimizar", "最小化", "縮到最小", "しまう", "Свернуть"},
	"Zoom":                  {"Zoom", "Réduire/agrandir", "Zoomen", "Zoom", "缩放", "縮放", "拡大/縮小", "Изменить масштаб"},
	"Full Screen":           {"Pantalla completa", "Plein écran", "Vollbild", "Tela Cheia", "全屏幕", "全螢幕", "フルスクリーン", "Полноэкранный режим"},
	// File dialogs
	"Open a card image folder (with dvr-manifest.txt)": {"Abrir una carpeta de imagen de la tarjeta (con dvr-manifest.txt)", "Ouvrir un dossier image de carte (avec dvr-manifest.txt)", "Kartenabbild-Ordner öffnen (mit dvr-manifest.txt)", "Abrir uma pasta de imagem do cartão (com dvr-manifest.txt)", "打开存储卡映像文件夹（含 dvr-manifest.txt）", "開啟記憶卡映像資料夾（含 dvr-manifest.txt）", "カードのイメージフォルダを開く（dvr-manifest.txt を含むもの）", "Открыть папку образа карты (с dvr-manifest.txt)"},
	"Open a card image file":                           {"Abrir un archivo de imagen de la tarjeta", "Ouvrir un fichier image de carte", "Kartenabbild-Datei öffnen", "Abrir um arquivo de imagem do cartão", "打开存储卡映像文件", "開啟記憶卡映像檔", "カードのイメージファイルを開く", "Открыть файл образа карты"},
	"Save exported video":                              {"Guardar el vídeo exportado", "Enregistrer la vidéo exportée", "Exportiertes Video speichern", "Salvar o vídeo exportado", "保存导出的视频", "儲存匯出的影片", "書き出した動画を保存", "Сохранить экспортированное видео"},
	"Choose where to save the %d exported videos":      {"Elige dónde guardar los %d vídeos exportados", "Choisissez où enregistrer les %d vidéos exportées", "Speicherort für die %d exportierten Videos wählen", "Escolha onde salvar os %d vídeos exportados", "选择保存 %d 个导出视频的位置", "選擇儲存 %d 部匯出影片的位置", "書き出した %d 本の動画の保存先を選択", "Выберите, куда сохранить экспортированные видео (%d)"},
	// The Windows updater
	"The DVR Viewer update wasn't installed (permission was declined or the installer failed). DVR Viewer is unchanged; you can try again later.": {
		"No se instaló la actualización de DVR Viewer (se denegó el permiso o falló el instalador). DVR Viewer no ha cambiado; puedes volver a intentarlo más tarde.",
		"La mise à jour de DVR Viewer n'a pas été installée (autorisation refusée ou échec de l'installation). DVR Viewer n'a pas été modifié ; vous pourrez réessayer plus tard.",
		"Das Update von DVR Viewer wurde nicht installiert (Berechtigung verweigert oder Installation fehlgeschlagen). DVR Viewer ist unverändert; Sie können es später erneut versuchen.",
		"A atualização do DVR Viewer não foi instalada (a permissão foi negada ou o instalador falhou). O DVR Viewer não foi alterado; você pode tentar de novo mais tarde.",
		"未安装 DVR Viewer 更新（权限被拒绝或安装程序失败）。DVR Viewer 未作任何更改，你可以稍后再试。",
		"未安裝 DVR Viewer 更新（權限遭拒或安裝程式失敗）。DVR Viewer 未做任何變更，你可以稍後再試。",
		"DVR Viewer のアップデートはインストールされませんでした（許可されなかったか、インストーラが失敗しました）。DVR Viewer は変更されていません。後でもう一度お試しください。",
		"Обновление DVR Viewer не установлено (в разрешении отказано или произошла ошибка установщика). DVR Viewer не изменён; можно попробовать позже.",
	},
}

var (
	langMu  sync.Mutex
	curLang = "en"
	numRe   = regexp.MustCompile(`\d+`)
)

// tr gives English text in the current language. Text with a number in it (the folder
// dialog's) is looked up with %d in place of the number.
func tr(en string) string { return trIn(currentLang(), en) }

func trIn(lang, en string) string {
	i := -1
	for k, l := range langOrder {
		if l == lang {
			i = k
		}
	}
	if i < 0 {
		return en
	}
	if t, ok := desktopText[en]; ok {
		return t[i]
	}
	if n := numRe.FindString(en); n != "" {
		if t, ok := desktopText[strings.Replace(en, n, "%d", 1)]; ok {
			return strings.Replace(t[i], "%d", n, 1)
		}
	}
	return en
}

func currentLang() string { langMu.Lock(); defer langMu.Unlock(); return curLang }

// validLang reports whether code is one of the app's languages.
func validLang(code string) bool {
	if code == "en" {
		return true
	}
	for _, l := range langOrder {
		if l == code {
			return true
		}
	}
	return false
}

// setLanguage switches the menus to a language and remembers it for the next start.
func setLanguage(code string) {
	if !validLang(code) {
		return
	}
	langMu.Lock()
	prev := curLang
	curLang = code
	langMu.Unlock()
	if dir, err := os.UserConfigDir(); err == nil {
		os.MkdirAll(filepath.Join(dir, "DVR Viewer"), 0o755)
		os.WriteFile(filepath.Join(dir, "DVR Viewer", "language"), []byte(code), 0o644)
	}
	relabelMenus(menuLabels(prev, code))
}

// savedLanguage is the language last used, if any.
func savedLanguage() string {
	if dir, err := os.UserConfigDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(dir, "DVR Viewer", "language")); err == nil && validLang(strings.TrimSpace(string(b))) {
			return strings.TrimSpace(string(b))
		}
	}
	return "en"
}

// menuLabels maps each menu title as it is now (in language from) to its title in language
// to. The menus may still be in English (as built) or already in another language.
func menuLabels(from, to string) map[string]string {
	m := map[string]string{}
	for en := range desktopText {
		cur := trIn(from, en)
		m[cur] = trIn(to, en)
		m[en] = trIn(to, en) // menus Wails rebuilt in English
	}
	return m
}
