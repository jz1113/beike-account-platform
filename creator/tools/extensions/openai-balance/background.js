/* global chrome, URL, clearTimeout, setTimeout */

const BILLING_ORIGIN = 'https://platform.openai.com';
const BILLING_URL = BILLING_ORIGIN + '/settings/organization/billing/overview';
const BEIKE_ORIGINS = new Set([
  'http://127.0.0.1:3000',
  'http://127.0.0.1:5173',
  'http://localhost:3000',
  'http://localhost:5173',
]);
const UNAVAILABLE = { status: 'unavailable' };
const READ_TIMEOUT = 10_000;

let currentRead;

function isBeikePage(sender) {
  if (sender.id || sender.frameId !== 0 || !Number.isInteger(sender.tab?.windowId)) return false;
  try {
    const origin = new URL(sender.url).origin;
    return BEIKE_ORIGINS.has(origin) && (sender.origin === undefined || sender.origin === origin);
  } catch {
    return false;
  }
}

async function closeBackgroundTab(id) {
  if (id === undefined) return;
  try {
    const tab = await chrome.tabs.get(id);
    if (!tab.active) await chrome.tabs.remove(id);
  } catch {
    // The browser or user may have already closed this tab.
  }
}

function finish(read, result) {
  if (currentRead !== read) return;
  currentRead = undefined;
  clearTimeout(read.timer);
  void closeBackgroundTab(read.tabId).finally(() => read.resolve(result));
}

async function openBillingTab(read, windowId) {
  try {
    // Assign the tab before navigation so the content script can establish ownership.
    const tab = await chrome.tabs.create({ windowId, active: false, url: 'about:blank' });
    if (currentRead !== read) {
      await closeBackgroundTab(tab.id);
      return;
    }
    if (tab.id === undefined) {
      finish(read, UNAVAILABLE);
      return;
    }
    read.tabId = tab.id;
    await chrome.tabs.update(tab.id, { url: BILLING_URL });
  } catch {
    finish(read, UNAVAILABLE);
  }
}

chrome.runtime.onMessageExternal.addListener((message, sender, respond) => {
  if (message?.type !== 'beike.openai.balance.read.v1' || !isBeikePage(sender)) return false;
  if (!currentRead) {
    const read = { tabId: undefined };
    read.result = new Promise(resolve => { read.resolve = resolve; });
    read.timer = setTimeout(() => finish(read, UNAVAILABLE), READ_TIMEOUT);
    currentRead = read;
    void openBillingTab(read, sender.tab.windowId);
  }
  currentRead.result.then(respond);
  return true;
});

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  const read = currentRead;
  if (read?.tabId === undefined || sender.id !== chrome.runtime.id
    || sender.tab?.id !== read.tabId || sender.frameId !== 0 || sender.url !== BILLING_URL
    || (sender.origin !== undefined && sender.origin !== BILLING_ORIGIN)) return false;
  if (message?.type === 'billing-ready') respond(true);
  if (message?.type === 'billing-balance' && Number.isSafeInteger(message.cents)) {
    finish(read, { status: 'ok', cents: message.cents });
  }
  return false;
});

chrome.tabs.onRemoved.addListener(tabId => {
  if (currentRead?.tabId === tabId) finish(currentRead, UNAVAILABLE);
});
