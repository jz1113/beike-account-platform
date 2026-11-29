/* global chrome, MutationObserver, clearTimeout, document, getComputedStyle, location, setTimeout */

(() => {
  const BILLING_URL = 'https://platform.openai.com/settings/organization/billing/overview';
  const LABEL = /^API\s*(?:credit\s*balance|(?:信用(?:额度|額度)?|积分|点数|额度|點數|額度)\s*(?:余额|餘額))$/iu;
  const DECIMAL = String.raw`(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d{2})?`;
  const AMOUNT = new RegExp(String.raw`^(-)?(?:(?:US\$|\$|USD)(-)?(${DECIMAL})|(${DECIMAL})(?:USD|美元))$`, 'i');
  const LABEL_ELEMENTS = 'span, div, p, dt, label, h2, h3, h4, strong';
  const DOM_TIMEOUT = 10_000;

  function parseCents(value) {
    const match = AMOUNT.exec(value.replace(/\s+/g, '').replace('−', '-'));
    if (!match || (match[1] && match[2])) return undefined;
    const [dollars, fraction = '00'] = (match[3] ?? match[4]).replaceAll(',', '').split('.');
    const cents = Number(dollars + fraction);
    if (!Number.isSafeInteger(cents)) return undefined;
    return match[1] || match[2] ? -cents : cents;
  }

  function isVisible(element) {
    return element.getClientRects().length > 0 && getComputedStyle(element).visibility === 'visible';
  }

  function readBalance() {
    if (location.href !== BILLING_URL) return undefined;
    const amounts = new Set();
    for (const element of document.querySelectorAll(LABEL_ELEMENTS)) {
      if (!LABEL.test(element.textContent.trim()) || !isVisible(element)) continue;
      const amountElement = element.nextElementSibling;
      if (!amountElement || !isVisible(amountElement)) continue;
      const cents = parseCents(amountElement.textContent);
      if (cents !== undefined) amounts.add(cents);
    }
    return amounts.size === 1 ? amounts.values().next().value : undefined;
  }

  async function start() {
    if (location.href !== BILLING_URL) return;
    const ownedTab = await chrome.runtime.sendMessage({ type: 'billing-ready' });
    if (ownedTab !== true) return;

    const observer = new MutationObserver(readAndReport);
    const timeout = setTimeout(() => observer.disconnect(), DOM_TIMEOUT);
    observer.observe(document.body, { childList: true, characterData: true, subtree: true, attributes: true });
    readAndReport();

    function readAndReport() {
      const cents = readBalance();
      if (cents === undefined) return;
      observer.disconnect();
      clearTimeout(timeout);
      void chrome.runtime.sendMessage({ type: 'billing-balance', cents }).catch(() => {});
    }
  }

  void start().catch(() => {});
})();
