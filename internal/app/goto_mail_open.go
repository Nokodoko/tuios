package app

import (
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Enter on a row of the mail feed opens the message in the mail client, in a
// popup over the panes: the client is where a message is read whole, answered
// and filed, with the keys the person already has for it.
//
// tuios does not know the mail client. It runs the program mailOpener names,
// from PATH, with what the feed knows of the message, and the program opens
// its client on that message:
//
//	tuios-mail-open ACCOUNT MESSAGE-ID ADDRESS SUBJECT
//
// ACCOUNT is the feed's account id. MESSAGE-ID is the message's Message-ID
// header without its angle brackets, empty when the serve does not carry
// one, and then ADDRESS and SUBJECT are what is left to find the message by.
// The popup closes when the program exits.

const (
	// mailOpener is the program that opens the mail client on a message.
	mailOpener = "tuios-mail-open"
	// The popup's size, as shares of the pane region.
	mailPopupWidth  = "92%"
	mailPopupHeight = "92%"
)

// mailOpenerPath finds mailOpener. Tests replace it.
var mailOpenerPath = func() (string, error) { return exec.LookPath(mailOpener) }

// mailOpenArgv is the opener's command line for a message.
func mailOpenArgv(opener string, msg icarusMail, address string) []string {
	return []string{opener, msg.Account, strings.Trim(strings.TrimSpace(msg.MessageID), "<>"), address, msg.Subject}
}

// openMail opens msg in the mail client, in a popup. It reports false, with
// a notice that says why, when there is no opener to run.
func (m *OS) openMail(msg icarusMail, address string) (tea.Cmd, bool) {
	opener, err := mailOpenerPath()
	if err != nil {
		m.ShowNotification("No mail client to open: put a program named "+mailOpener+" on PATH. docs/KEYBINDINGS.md says what it is given",
			"warning", m.Settings.NotificationDuration*2)
		return nil, false
	}
	argv := mailOpenArgv(opener, msg, address)
	const title = "Mail"
	if m.IsDaemonSession && m.DaemonClient != nil {
		req := commandPopupRequest{
			Session: m.SessionName, Title: title, Command: argv,
			Width: mailPopupWidth, Height: mailPopupHeight, Workspace: m.CurrentWorkspace,
			Host: m.AttachedHost, Build: m.DaemonClient.ClientVersion(),
		}
		return func() tea.Msg { return CommandRanMsg{Label: title, Err: commandPopupOpener(req)} }, true
	}
	if w := m.newLocalPopup("", title, mailPopupWidth, mailPopupHeight, argv); w != nil {
		m.FocusWindow(len(m.Windows) - 1)
		m.EnterTerminalMode()
		m.MarkAllDirty()
	}
	return nil, true
}
