//go:build !(darwin && !cgo)

package tray

import (
	"fyne.io/systray"

	"tubbyfish.com/link/internal/status"
)

func Run(c Controller) error {
	systray.Run(func() { onReady(c) }, func() {})
	return nil
}

func onReady(c Controller) {
	icons := map[string][]byte{
		"online":     iconBytes(colorOnline),
		"connecting": iconBytes(colorConnecting),
		"offline":    iconBytes(colorOffline),
	}
	systray.SetTitle("")
	mStatus := systray.AddMenuItem("Starting…", "")
	mStatus.Disable()
	mAccount := systray.AddMenuItem("", "")
	mAccount.Disable()
	systray.AddSeparator()
	mOpen := systray.AddMenuItem("Open TubbyFish", "Open TubbyFish in the browser")
	mSignIn := systray.AddMenuItem("Sign in again", "")
	mSignOut := systray.AddMenuItem("Sign out", "Remove this computer's sign-in")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Quit TubbyFish Link", "")

	lastIcon := ""
	update := func() {
		s := c.Snapshot()
		line, tip := texts(s)
		mStatus.SetTitle(line)
		systray.SetTooltip(tip)
		if s.SignedIn {
			mAccount.SetTitle("Account: " + accountLabel(s))
			mAccount.Show()
			mSignIn.SetTitle("Sign in again")
			mSignOut.Enable()
		} else {
			mAccount.Hide()
			mSignIn.SetTitle("Sign in")
			mSignOut.Disable()
		}
		icon := "connecting"
		switch s.State {
		case status.Online, status.Standby:
			icon = "online"
		case status.SignedOut, status.Unauthorized, status.HostKeyProblem, status.Error:
			icon = "offline"
		}
		if icon != lastIcon {
			systray.SetIcon(icons[icon])
			lastIcon = icon
		}
	}
	update()
	changes := c.Subscribe()
	go func() {
		for {
			select {
			case <-c.Done():
				systray.Quit()
				return
			case <-changes:
				update()
			case <-mOpen.ClickedCh:
				go c.Open()
			case <-mSignIn.ClickedCh:
				go c.Login()
			case <-mSignOut.ClickedCh:
				go c.Logout()
			case <-mQuit.ClickedCh:
				c.Quit()
			}
		}
	}()
}
