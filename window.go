package main

import (
	"context"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalworkhorse-ai/opencourseauthor/app"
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
		return ask(desktop, "Unsaved changes", "There may be unsaved changes. Continue without saving?", "Continue", "Cancel")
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
				desktop.Dialog.Error().SetTitle("Cannot open this file").SetMessage(err.Error()).Show()
				return
			}
			win.SetURL(page)
		}()
	})

	checkForUpdates := setUpUpdates(desktop, discard, &quitting)
	menu := desktop.Menu.New()
	menu.AddRole(application.AppMenu)
	file := menu.AddSubmenu("File")
	file.Add("New").SetAccelerator("CmdOrCtrl+N").OnClick(func(*application.Context) { win.ExecJS("newFile()") })
	file.Add("Open…").SetAccelerator("CmdOrCtrl+O").OnClick(func(*application.Context) { win.ExecJS("openFile()") })
	file.Add("Save").SetAccelerator("CmdOrCtrl+S").OnClick(func(*application.Context) { win.ExecJS("save()") })
	if checkForUpdates != nil {
		file.AddSeparator()
		file.Add("Check for Updates…").OnClick(func(*application.Context) { go checkForUpdates() })
	}
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	desktop.Menu.SetApplicationMenu(menu)

	return desktop.Run()
}

// setUpUpdates loads a new version in the background, after the start and once
// a day, and then asks one question: restart now? Without a version, address
// and key, as in development builds, there are no updates and the result is nil.
func setUpUpdates(desktop *application.App, discard func() bool, quitting *atomic.Bool) (check func()) {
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
		release, err := desktop.Updater.Check(context.Background())
		if err == nil && release != nil {
			err = desktop.Updater.DownloadAndInstall(context.Background())
		}
		switch {
		case err != nil:
			log.Print("updates: ", err) // offline is fine, there is a next time
			if asked {
				desktop.Dialog.Error().SetTitle("Update").SetMessage("Looking for updates did not work. Please try again later.").Show()
			}
		case release == nil:
			if asked {
				desktop.Dialog.Info().SetTitle("Update").SetMessage("You have the latest version, " + version + ".").Show()
			}
		// The updater waits only 30 seconds for the program to end, so ask
		// about unsaved changes before the restart.
		case ask(desktop, "Update", "Version "+release.Version+" is ready. Restart now?", "Restart", "Later") && discard():
			quitting.Store(true)
			if err := desktop.Updater.Restart(context.Background()); err != nil {
				quitting.Store(false)
				log.Print("updates: ", err)
				desktop.Dialog.Error().SetTitle("Update").SetMessage("The update could not be installed. You can keep working with this version.").Show()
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
