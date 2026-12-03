import { setTimeout as sleep } from 'node:timers/promises';

const maxAttempts = 3;
const waitBudgetMS = 60_000;
const transientStatus = /\b(?:429|502|503|504)\b/;
const temporaryNetworkError = /\b(?:ConnectTimeoutException|SocketTimeoutException|EAI_AGAIN)\b|connection (?:reset|refused|timed out)|read timed out|network is unreachable|temporary failure in name resolution|remote host terminated the handshake/i;
const permanentGradleError = /checksum (?:mismatch|verification fail)|dependency verification failed|verification of gradle distribution failed|\b(?:401|403|404)\b.*(?:from server|Unauthorized|Forbidden|Not Found)|could not find [\w.-]+:[\w.-]+|could not parse|invalid (?:dependency|notation|module|metadata|POM)|script compilation errors?|unresolved reference|failed to authenticate|PKIX path building failed/i;
const httpFailure = /received status code\s+(\d{3})|\bHTTP(?: error)?\s+(\d{3})\b|\bServer returned HTTP response code:\s*(\d{3})/gi;

export function transientGradleFailure(log) {
  if (permanentGradleError.test(log)) return false;
  const statusCodes = Array.from(log.matchAll(httpFailure), (match) => match.slice(1).find(Boolean));
  if (statusCodes.some((code) => !transientStatus.test(code))) return false;
  return statusCodes.length > 0 || temporaryNetworkError.test(log);
}

export function offlineCacheMiss(log) {
  // Prefer the explicit offline diagnostics even when Gradle wraps them in
  // "Could not find" as part of describing the offline resolution failure.
  const offline = /no cached (?:version|listing|data|resource|artifact)|not available (?:for|in) offline mode|offline mode is enabled/i;
  const unresolvedPlugin = /^- Plugin Repositories \(could not resolve plugin artifact /im;
  const otherLines = log.split(/\r?\n/).filter((line) => !/could not find/i.test(line)).join('\n');
  return (offline.test(log) || unresolvedPlugin.test(log)) && !permanentGradleError.test(otherLines);
}

export function retryAfter(value, now = Date.now()) {
  if (!value) return 0;
  if (/^\d+$/.test(value)) return Number(value) * 1000;
  const date = Date.parse(value);
  return Number.isNaN(date) ? 0 : Math.max(0, date - now);
}

export async function acquire(name, run, { report = console.warn, wait = sleep, random = Math.random, onRetry = () => {} } = {}) {
  let waited = 0;
  for (let attempt = 1; ; attempt++) {
    const result = await run();
    if (result.ok || !result.transient || attempt === maxAttempts) return result;
    const delay = Math.max(result.retryAfter ?? 0, 2000 * 2 ** (attempt - 1) + Math.floor(random() * 1000));
    if (delay > waitBudgetMS - waited) {
      report(`${name}: server retry delay exceeds the remaining ${waitBudgetMS - waited} ms budget`);
      return result;
    }
    report(`${name}: transient failure on attempt ${attempt}/${maxAttempts}, retrying in ${delay} ms`);
    onRetry();
    waited += delay;
    await wait(delay);
  }
}
