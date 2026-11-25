export { Terminal } from "@xterm/xterm";
export { FitAddon } from "@xterm/addon-fit";

// xterm 6.0.0's public onData mixes keystrokes with automatic replies. Its
// internal onUserInput fires immediately before onData, including IME and
// paste. Keep this one version-bound hook here, with the bundled dependency.
// The desktop terminal already answers device queries; a phone observer
// must not answer a second time or seize the size because of a query.
export function onUserData(term, send) {
  let typed = false;
  const input = term._core.coreService.onUserInput(() => { typed = true; });
  const data = term.onData(value => {
    const user = typed;
    typed = false;
    if (user) send(value);
  });
  return { dispose() { input.dispose(); data.dispose(); } };
}
