package main

import (
	"context"
	"log"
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

func window(server *app.Server) error {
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
	server.AskPage = func(name string) (string, error) {
		return desktop.Dialog.SaveFile().SetFilename(name).AddFilter("HTML", "*.html").AttachToWindow(win).PromptForSingleSelection()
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
	// A double click on an .h5p file.
	desktop.Event.OnApplicationEvent(events.Common.ApplicationOpenedWithFile, func(e *application.ApplicationEvent) {
		file := e.Context().Filename()
		go func() {
			if !discard() {
				return
			}
			if err := server.Open(file); err != nil {
				desktop.Dialog.Error().SetTitle(server.Texts().Dialogs["cannotOpen"]).SetMessage(err.Error()).Show()
				return
			}
			win.SetURL(page)
		}()
	})

	checkForUpdates := setUpUpdates(desktop, server, discard, &quitting)
	setMenu := func() {
		text := server.Texts().Menu
		menu := desktop.Menu.New()
		menu.AddRole(application.AppMenu)
		file := menu.AddSubmenu(text["file"])
		run := func(script string) func(*application.Context) {
			return func(*application.Context) { win.ExecJS(script) }
		}
		file.Add(text["new"]).SetAccelerator("CmdOrCtrl+N").OnClick(run("newFile()"))
		file.Add(text["open"]).SetAccelerator("CmdOrCtrl+O").OnClick(run("openFile()"))
		file.Add(text["save"]).SetAccelerator("CmdOrCtrl+S").OnClick(run("save()"))
		file.Add(text["page"]).OnClick(run("savePage()"))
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
		menu.AddSubmenu(text["help"]).Add(text["tour"]).OnClick(run("startTour()"))
		desktop.Menu.SetApplicationMenu(menu)
	}
	setMenu()
	server.LanguageChanged = func() { application.InvokeAsync(setMenu) }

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
