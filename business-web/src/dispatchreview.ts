// Work lists stay in memory. Their owners supply only authorized records
// and remove them on scope changes. Opening a disclosure never reads data.
export function reviewBox(before: HTMLElement, prefix: string, title: string, help: string) {
  const doc = before.ownerDocument;
  function child<K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, text = '', style = '') {
    const n = doc.createElement(tag);
    n.textContent = text; n.className = style; parent.append(n); return n;
  }
  const box = doc.createElement('details');
  box.id = prefix; box.hidden = true; before.before(box);
  child(box, 'summary', title);
  child(box, 'p', help, 'field-help');
  const controls = child(box, 'div', '', 'field-grid');
  const actions = child(box, 'div', '', 'state-actions');
  const status = child(box, 'p');
  status.id = prefix + '-status'; status.setAttribute('role', 'status');
  const results = child(box, 'ul', '', 'record-list');
  results.id = prefix + '-list';
  function action(host: HTMLElement, text: string, run: () => void, label?: string) {
    const button = child(host, 'button', text, 'button-quiet');
    button.type = 'button';
    if (label) button.setAttribute('aria-label', text + ' · ' + label);
    button.onclick = run; return button;
  }
  function select(key: string, title: string, choices: Record<string, string>) {
    const wrap = child(controls, 'div'), id = prefix + '-' + key;
    child(wrap, 'label', title).htmlFor = id;
    const field = child(wrap, 'select');
    field.id = id;
    for (const [key, name] of Object.entries(choices)) child(field, 'option', name).value = key;
    return field;
  }
  function row(title: string, description: string) {
    const item = child(results, 'li');
    child(item, 'strong', title);
    if (description) child(item, 'p', description);
    return item;
  }
  function clear() { status.textContent = ''; results.replaceChildren(); }
  function show(visible: boolean) {
    clear(); box.hidden = !visible;
    if (!visible) {
      box.open = false;
      for (const field of controls.querySelectorAll('select')) field.selectedIndex = 0;
    }
    return visible;
  }
  return { box, child, controls, actions, action, select, row, status, results, show, clear };
}

export function intervalLabel(milliseconds: number) {
  const minutes = Math.floor(milliseconds / 60_000);
  return minutes >= 60 ? Math.floor(minutes / 60) + ' h' + (minutes % 60 ? ' ' + minutes % 60 + ' min' : '') :
    minutes > 0 ? minutes + ' min' : milliseconds > 0 ? 'menos de 1 min' : '0 min';
}
