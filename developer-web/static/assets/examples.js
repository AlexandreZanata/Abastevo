// Keep the tutorial on the first screen on small devices.
const index = document.getElementById('docs-index');
if (index) {
  const wide = matchMedia('(min-width: 64rem)');
  const adjustIndex = () => { index.open = wide.matches; };
  adjustIndex();
  wide.addEventListener('change', adjustIndex);
}

// Only public code samples have copy buttons. They remain selectable if
// clipboard access is unavailable or the page has no JavaScript.
for (const button of document.querySelectorAll('button[data-copy]')) {
  const code = document.getElementById(button.dataset.copy);
  if (code?.tagName !== 'CODE' || !navigator.clipboard?.writeText) continue;
  const label = button.textContent;
  button.hidden = false;
  button.setAttribute('aria-live', 'polite');
  button.addEventListener('click', async () => {
    button.disabled = true;
    try {
      await navigator.clipboard.writeText(code.textContent);
      button.textContent = 'Copiado';
    } catch {
      button.textContent = 'Selecione o código e copie';
    }
    setTimeout(() => {
      button.textContent = label;
      button.disabled = false;
    }, 1800);
  });
}
