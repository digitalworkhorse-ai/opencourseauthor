package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/ai"
	"github.com/digitalworkhorse-ai/opencourseauthor/app"
	"github.com/digitalworkhorse-ai/opencourseauthor/lang"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/endpoint"
)

func window(server *app.Server, start *app.Start) error {
	var desktop *application.App
	var quitting atomic.Bool

	var asking sync.Mutex
	discard := func() bool {
		if !server.Unsaved() {
			return true
		}
		if !asking.TryLock() {
			return false // one question at a time
		}
		defer asking.Unlock()
		text := server.Texts().Dialogs
		return ask(desktop, text["unsaved"], text["unsavedText"], text["continue"], text["cancel"])
	}
	// mayQuit covers closing the window, quitting and restarting for an update.
	mayQuit := func() bool {
		if quitting.Load() || !server.Unsaved() {
			return true
		}
		go func() {
			if discard() {
				quitting.Store(true)
				desktop.Quit()
			}
		}()
		return false
	}

	desktop = application.New(application.Options{
		Name:             "OpenCourseAuthor",
		Description:      "Authoring tool for interactive learning content",
		Assets:           application.AssetOptions{Handler: server, DisableLogging: true},
		FileAssociations: []string{".h5p"},
		ShouldQuit:       mayQuit,
		Mac:              application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Linux:            application.LinuxOptions{ApplicationID: "com.opencourseauthor.app"}, // like the name of scripts/linux.desktop
	})
	server.UseAI(ai.Keychain{}, func(address string) {
		if err := desktop.Browser.OpenURL(address); err != nil {
			log.Print(err)
		}
	})
	server.WatchFolder(context.Background())
	page := "/"
	if runtime.GOOS == "darwin" {
		page = "/?titlebar" // the green bar is the title bar
	}
	win := desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "OpenCourseAuthor", Width: 1280, Height: 820, MinWidth: 900, MinHeight: 560, URL: page,
		Mac: application.MacWindow{TitleBar: application.MacTitleBarHiddenInset, InvisibleTitleBarHeight: 56},
	})
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !mayQuit() {
			e.Cancel()
		}
	})
	server.AskFile = func() (string, error) {
		if !discard() {
			return "", nil
		}
		return desktop.Dialog.OpenFile().AddFilter("H5P", "*.h5p").AttachToWindow(win).PromptForSingleSelection()
	}
	server.AskVideo = func() (string, error) {
		return desktop.Dialog.OpenFile().AddFilter("Video", "*.mp4;*.webm").AttachToWindow(win).PromptForSingleSelection()
	}
	server.AskMaterial = func(folder bool) ([]string, error) {
		dialog := desktop.Dialog.OpenFile().AttachToWindow(win)
		if folder {
			dialog.CanChooseDirectories(true).CanChooseFiles(false)
			path, err := dialog.PromptForSingleSelection()
			if path == "" {
				return nil, err
			}
			return []string{path}, err
		}
		return dialog.AddFilter(server.Texts().Dialogs["material"], app.MaterialEndings()).PromptForMultipleSelection()
	}
	server.AskMedia = func(kind string, many bool) ([]string, error) {
		label := server.Texts().Dialogs[map[string]string{"image": "picture", "audio": "audio"}[kind]]
		dialog := desktop.Dialog.OpenFile().AddFilter(label, app.MediaEndings(kind)).AttachToWindow(win)
		if many {
			return dialog.PromptForMultipleSelection()
		}
		file, err := dialog.PromptForSingleSelection()
		if file == "" {
			return nil, err
		}
		return []string{file}, err
	}
	server.AskPage = func(name string) (string, error) {
		return desktop.Dialog.SaveFile().SetFilename(name).AddFilter(strings.ToUpper(filepath.Ext(name)[1:]), "*"+filepath.Ext(name)).AttachToWindow(win).PromptForSingleSelection()
	}
	server.AskAsset = func(kind string) (string, error) {
		return desktop.Dialog.OpenFile().AddFilter(server.Texts().Dialogs[kind], app.AssetEndings(kind)).AttachToWindow(win).PromptForSingleSelection()
	}
	server.AskDesign = func(name string) (string, error) {
		label := server.Texts().Dialogs["design"]
		if name == "" {
			return desktop.Dialog.OpenFile().AddFilter(label, "*"+app.DesignEnding).AttachToWindow(win).PromptForSingleSelection()
		}
		return desktop.Dialog.SaveFile().SetFilename(name).AddFilter(label, "*"+app.DesignEnding).AttachToWindow(win).PromptForSingleSelection()
	}
	server.MayDiscard = discard
	server.AskTarget = func(name string) (string, error) {
		return desktop.Dialog.SaveFile().SetFilename(name).AddFilter("H5P", "*.h5p").AttachToWindow(win).PromptForSingleSelection()
	}
	cannotOpen := func(err error) {
		desktop.Dialog.Error().SetTitle(server.Texts().Dialogs["cannotOpen"]).SetMessage(server.Said(err).Error()).Show()
	}
	// A double click on an .h5p file.
	desktop.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		file := e.Context().Filename()
		if start.Repeats(file) {
			return // main has opened it
		}
		go func() {
			if !discard() {
				return
			}
			if err := server.Open(file); err != nil {
				cannotOpen(err)
				return
			}
			win.SetURL(page)
		}()
	})

	checkForUpdates := setUpUpdates(desktop, server, discard, &quitting)
	if checkForUpdates != nil {
		server.CheckForUpdates = func() { go checkForUpdates() }
	}
	server.ShowProtocols = func() error {
		folder := server.ProtocolFolder()
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		return desktop.Env.OpenFileManager(folder, false)
	}
	// Windows shows no menu bar, the settings in the window have everything.
	// The menu is still set there, because Wails takes its shortcuts from it.
	setMenu := func() {
		text := server.Texts().Menu
		menu := desktop.Menu.New()
		run := func(script string) func(*application.Context) {
			return func(*application.Context) { win.ExecJS(script) }
		}
		if runtime.GOOS == "darwin" {
			// Like application.AppMenu, with the settings in their usual place.
			own := menu.AddSubmenu("OpenCourseAuthor")
			own.AddRole(application.About)
			own.AddSeparator()
			own.Add(text["settings"]).SetAccelerator("CmdOrCtrl+,").OnClick(run("shortcut(',')"))
			own.AddSeparator()
			own.AddRole(application.ServicesMenu)
			own.AddSeparator()
			own.AddRole(application.Hide)
			own.AddRole(application.HideOthers)
			own.AddRole(application.UnHide)
			own.AddSeparator()
			own.AddRole(application.Quit)
		}
		file := menu.AddSubmenu(text["file"])
		file.Add(text["new"]).SetAccelerator("CmdOrCtrl+N").OnClick(run("shortcut('n')"))
		file.Add(text["home"]).OnClick(run("goHome()"))
		file.Add(text["open"]).SetAccelerator("CmdOrCtrl+O").OnClick(run("shortcut('o')"))
		file.Add(text["save"]).SetAccelerator("CmdOrCtrl+S").OnClick(run("save()"))
		file.Add(text["material"]).OnClick(run("showMaterial()"))
		file.Add(text["page"]).OnClick(run("savePage()"))
		file.Add(text["scorm"]).OnClick(run("saveScorm()"))
		if checkForUpdates != nil {
			file.AddSeparator()
			file.Add(text["updates"]).OnClick(func(*application.Context) { go checkForUpdates() })
		}
		menu.AddRole(application.EditMenu)
		languages := menu.AddSubmenu(text["language"])
		for _, l := range lang.All() {
			languages.AddRadio(l.Name, l.Name == server.Texts().Name).OnClick(run("setLanguage('" + l.Code + "')"))
		}
		menu.AddRole(application.WindowMenu)
		help := menu.AddSubmenu(text["help"])
		help.Add(text["tour"]).OnClick(run("startTour()"))
		if folder := server.ProtocolFolder(); folder != "" {
			help.AddSeparator()
			on := server.ProtocolOn()
			help.AddCheckbox(text["protocol"], on).OnClick(run(fmt.Sprintf("setProtocol(%t)", !on)))
			help.Add(text["protocols"]).OnClick(func(*application.Context) {
				if err := server.ShowProtocols(); err != nil {
					log.Print(err)
				}
			})
		}
		desktop.Menu.SetApplicationMenu(menu)
	}
	setMenu()
	// The page asks for its texts once it runs. Only then is the language of the
	// user known, and a dialog can be shown.
	var told sync.Once
	server.LanguageChanged = func() {
		application.InvokeAsync(setMenu)
		if start != nil && start.Err != nil {
			told.Do(func() { go cannotOpen(start.Err) })
		}
	}

	return desktop.Run()
}

// setUpUpdates loads a new version in the background, after the start and once
// a day, and then asks one question: restart now? Without a version, address
// and key, as in development builds, there are no updates and the result is nil.
func setUpUpdates(desktop *application.App, server *app.Server, discard func() bool, quitting *atomic.Bool) (check func()) {
	if version == "dev" || updateURL == "" || updateKey == "" {
		return nil
	}
	source, err := endpoint.New(endpoint.Config{URL: updateURL})
	if err == nil {
		err = desktop.Updater.Init(updater.Config{
			CurrentVersion: version,
			Providers:      []updater.Provider{source},
			PublicKey:      []byte("-----BEGIN PUBLIC KEY-----\n" + updateKey + "\n-----END PUBLIC KEY-----\n"),
			Window:         updater.WindowNone,
		})
	}
	if err != nil {
		log.Print("updates: ", err)
		return nil
	}
	var running sync.Mutex
	run := func(asked bool) {
		if !running.TryLock() {
			return
		}
		defer running.Unlock()
		text := server.Texts().Dialogs
		release, err := desktop.Updater.Check(context.Background())
		if err == nil && release != nil {
			err = desktop.Updater.DownloadAndInstall(context.Background())
		}
		switch {
		case err != nil:
			log.Print("updates: ", err) // offline is fine, there is a next time
			if asked {
				desktop.Dialog.Error().SetTitle(text["update"]).SetMessage(text["updateOffline"]).Show()
			}
		case release == nil:
			if asked {
				desktop.Dialog.Info().SetTitle(text["update"]).SetMessage(strings.ReplaceAll(text["updateLatest"], "{version}", version)).Show()
			}
		// The updater waits only 30 seconds for the program to end, so ask
		// about unsaved changes before the restart.
		case ask(desktop, text["update"], strings.ReplaceAll(text["updateReady"], "{version}", release.Version), text["restart"], text["later"]) && discard():
			quitting.Store(true)
			if err := desktop.Updater.Restart(context.Background()); err != nil {
				quitting.Store(false)
				log.Print("updates: ", err)
				desktop.Dialog.Error().SetTitle(text["update"]).SetMessage(text["updateFailed"]).Show()
			}
		}
	}
	desktop.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go func() {
			for {
				run(false)
				time.Sleep(24 * time.Hour)
			}
		}()
	})
	return func() { run(true) }
}

// ask shows a question with two buttons and returns whether the user picked
// yes. It blocks, so never call it on the main thread.
func ask(desktop *application.App, title, message, yes, no string) bool {
	answer := make(chan bool, 1)
	dialog := desktop.Dialog.Question().SetTitle(title).SetMessage(message)
	dialog.AddButton(yes).OnClick(func() { answer <- true })
	cancel := dialog.AddButton(no).OnClick(func() { answer <- false })
	dialog.SetDefaultButton(cancel).SetCancelButton(cancel)
	dialog.Show()
	return <-answer
}
