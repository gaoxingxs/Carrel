//go:build !windows

package desktop

func shutdownNotifications() {}

// desktopNotification is MyGo's notification elsewhere.
func (a *App) desktopNotification(id, title, body string) { a.mygoNotification(id, title, body) }

// refreshShellIcon has nothing to refresh outside Windows.
func refreshShellIcon(string) {}
