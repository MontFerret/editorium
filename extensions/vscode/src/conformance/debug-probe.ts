const pendingDiagnostics = [
  'The runtime configuration file changed or became unreadable. Use Ferret: Reload Runtimes.',
  'Use Ferret: Reload Runtimes to adopt the saved runtime configuration.',
];
const unavailableWireRuntime = /^runtime "([^"\r\n]+)": connect runtime "\1": runtime unavailable$/;
// The fixture uses IPv4 loopback. The operating system supplies the final socket error text.
const transportClose = /^write tcp 127\.0\.0\.1:\d+->127\.0\.0\.1:\d+: (?:write|wsasend): [^\r\n]+$/;

export function requireDebugDiagnostic(name: string, messages: readonly string[]): string {
  const diagnostic = messages[0];
  if (messages.length !== 1 || !diagnostic || !/reload runtimes|runtime.*unavailable/i.test(diagnostic)) {
    throw new Error(`Debug probe ${name} expected a runtime rejection diagnostic. Observed ${JSON.stringify(messages)}`);
  }
  return diagnostic;
}

export async function observeDebugStart(
  start: () => Thenable<boolean>,
): Promise<{ started: boolean; dialogDiagnostic?: string }> {
  try {
    return { started: await start() };
  } catch (error) {
    // The pinned workbench throws instead of showing a startup dialog in tests.
    // An exception from this call itself is attributable to this particular launch.
    const prefix = 'DialogService: refused to show dialog in tests. Contents: ';
    if (!(error instanceof Error) || !error.message.startsWith(prefix)) throw error;
    let diagnostic = error.message;
    while (diagnostic.startsWith(prefix)) diagnostic = diagnostic.slice(prefix.length);
    const [headline = '', ...lines] = diagnostic.split('\n');
    const detail = lines.join('\n');
    const unavailable = unavailableWireRuntime.test(headline) &&
      (!detail || detail.startsWith('connection error: ') || transportClose.test(detail));
    if (!pendingDiagnostics.includes(diagnostic) && !unavailable) throw error;
    return { started: false, dialogDiagnostic: diagnostic };
  }
}
