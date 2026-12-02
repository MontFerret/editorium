const pendingDiagnostics = [
  'The runtime configuration file changed or became unreadable. Use Ferret: Reload Runtimes.',
  'Use Ferret: Reload Runtimes to adopt the saved runtime configuration.',
];
const unavailableWireRuntime = /^runtime "([^"\r\n]+)": connect runtime "\1": runtime unavailable$/;
const transportClose = [
  /^write tcp [^\r\n]+: write: broken pipe$/,
  /^write tcp [^\r\n]+: wsasend: An existing connection was forcibly closed by the remote host\.$/,
  /^write tcp [^\r\n]+: wsasend: An established connection was aborted by the software in your host machine\.$/,
];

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
      (!detail || detail.startsWith('connection error: ') || transportClose.some(pattern => pattern.test(detail)));
    if (!pendingDiagnostics.includes(diagnostic) && !unavailable) throw error;
    return { started: false, dialogDiagnostic: diagnostic };
  }
}
