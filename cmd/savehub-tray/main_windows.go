//go:build windows

// Command savehub-tray is SaveHub for Windows: a tray icon that runs the
// bundled Syncthing (or connects to the user's own) and the SaveHub server.
package main

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"savehub/internal/desktop"
)

//go:embed savehub.ico
var icon []byte

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func main() {
	s, err := desktop.Load()
	if err != nil {
		fatal("Couldn't read SaveHub's settings:\n" + err.Error())
	}
	// One SaveHub per user: a second launch just opens the web page.
	name, _ := windows.UTF16PtrFromString(`Local\SaveHubTray`)
	if _, err := windows.CreateMutex(nil, false, name); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		open(s.URL())
		return
	}
	os.MkdirAll(desktop.LogDir(), 0o755)
	lf, _ := os.OpenFile(filepath.Join(desktop.LogDir(), "tray.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	log := slog.New(slog.NewTextHandler(lf, nil))
	exe, _ := os.Executable()
	app := &desktop.App{S: s, BinDir: filepath.Dir(exe), Log: log}
	systray.Run(func() { onReady(app) }, app.Stop)
}

func onReady(app *desktop.App) {
	systray.SetIcon(icon)
	systray.SetTooltip("SaveHub")
	mStatus := systray.AddMenuItem("Starting…", "")
	mStatus.Disable()
	systray.AddSeparator()
	mOpen := systray.AddMenuItem("Open SaveHub", "Open SaveHub in your browser")
	mSync := systray.AddMenuItem("Open Syncthing", "Open Syncthing's own page (advanced)")
	mLib := systray.AddMenuItem("Open save library folder", app.S.LibraryDir)
	mLogs := systray.AddMenuItem("Open logs folder", desktop.LogDir())
	systray.AddSeparator()
	mAuto := systray.AddMenuItemCheckbox("Start SaveHub when I sign in", "", autostartOn())
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Quit SaveHub", "Stop syncing until SaveHub is started again")

	systray.SetOnTapped(func() { open(app.S.URL()) })
	app.OnState = func(st desktop.State) {
		mStatus.SetTitle(st.Summary())
		systray.SetTooltip("SaveHub · " + st.Summary())
	}
	app.OnReady = func(first bool) {
		if first {
			open(app.S.URL() + "/welcome")
		}
	}
	if err := checkBinaries(app); err != nil {
		mStatus.SetTitle("Couldn't start")
		go fatal(err.Error())
		return
	}
	if err := app.Start(); err != nil {
		mStatus.SetTitle("Couldn't start")
		go message("SaveHub couldn't start:\n" + err.Error())
	}
	go func() {
		for {
			select {
			case <-mOpen.ClickedCh:
				open(app.S.URL())
			case <-mSync.ClickedCh:
				open(app.S.SyncthingGUI())
			case <-mLib.ClickedCh:
				open(app.S.LibraryDir)
			case <-mLogs.ClickedCh:
				open(desktop.LogDir())
			case <-mAuto.ClickedCh:
				on := !mAuto.Checked()
				if err := setAutostart(on); err != nil {
					message("Couldn't change the startup setting:\n" + err.Error())
					continue
				}
				if on {
					mAuto.Check()
				} else {
					mAuto.Uncheck()
				}
			case <-mQuit.ClickedCh:
				mStatus.SetTitle("Stopping…")
				systray.Quit()
				return
			}
		}
	}()
}

func checkBinaries(app *desktop.App) error {
	need := []string{"savehub-server.exe"}
	if app.S.Mode == desktop.ModeBundled {
		need = append(need, "syncthing.exe")
	}
	for _, n := range need {
		if _, err := os.Stat(filepath.Join(app.BinDir, n)); err != nil {
			return fmt.Errorf("%s is missing from %s. Reinstall SaveHub to fix this", n, app.BinDir)
		}
	}
	return nil
}

func open(target string) {
	verb, _ := windows.UTF16PtrFromString("open")
	t, _ := windows.UTF16PtrFromString(target)
	windows.ShellExecute(0, verb, t, nil, nil, windows.SW_SHOWNORMAL)
}

func message(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString("SaveHub")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONWARNING)
}

func fatal(text string) {
	message(text)
	os.Exit(1)
}

func autostartOn() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("SaveHub")
	return err == nil
}

func setAutostart(on bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("SaveHub"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("SaveHub", `"`+exe+`"`)
}
