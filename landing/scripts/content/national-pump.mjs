import { readFileSync } from 'node:fs';

// Share clip geometry with the visible faces of the official mark. The
// transformed logo is only 80 user units across, but keeps its full precision.
const logo = readFileSync(new URL('../../static/assets/brand/abastevo-logo.svg', import.meta.url), 'utf8')
  .split('<defs>')[1].split('</svg>')[0].replaceAll('id="', 'id="pump-logo-').replaceAll('url(#', 'url(#pump-logo-')
  .replace(/<clipPath id="pump-logo-clip-(a|leg|green)"><path [^>]*\/><\/clipPath>/g,
    (_, name) => `<clipPath id="pump-logo-clip-${name}"><use href="#pump-logo-${name}-front"/></clipPath>`);

const gradient = (id, stops, angle = '') =>
  `<linearGradient id="pump-${id}" ${angle}>${stops.split(' ').map(stop => {
    const [at, color, opacity] = stop.split(':');
    return `<stop offset="${at}%" stop-color="#${color}"${opacity ? ` stop-opacity="${opacity}"` : ''}/>`;
  }).join('')}</linearGradient>`;

const vertical = 'x2="0" y2="1"';
const paint = [
  gradient('rim', '0:b6b6b6 14:c1c1c1 38:99999a 86:838386 100:676767', vertical),
  gradient('side', '0:e2e1e0 49:fefefe 60:d4d4d5 77:c6c6c8 94:b6b6b8 100:aaa9ab'),
  gradient('front', '0:cdcbca 2:fff 5:eee 13:f8f8f8 25:e9e8e7 52:f2f1f0 80:eae9e9 92:dedddd 97:fff 100:cac9c9', 'x1="0" y1=".38" x2=".99" y2=".45"'),
  gradient('crown', '0:bdbbb9 3:fff 8:fff:.06 36:fff:.26 64:fff:0 100:777:.15', vertical),
  gradient('chrome', '0:424242 2:959595 5:fff 8:aaa 17:727272 30:bbb 42:888 61:b8b8b7 72:686867 79:eee 83:fff 88:999 100:636363'),
  gradient('steel', '0:151515 8:777 16:f1f0ed 29:aaa 44:fff 67:888 84:555 94:bbb 100:222'),
  gradient('edge', '0:fff 18:929292 45:575757 65:aaa 83:eee 96:777 100:454545', vertical),
  gradient('glass', '0:212123 16:101012 57:090a0c 100:202124', 'x2=".2" y2="1"'),
  gradient('pit', '0:050505 38:131313 65:1f1f1f 100:080808', 'x2=".84" y2="1"'),
  gradient('rubber', '0:101012 8:29292c 13:39393c 22:181819 34:050505 60:0a0a0a 72:28282c 78:1b1b1f 93:060606 100:161618'),
  gradient('coat', '0:001122:.64 7:fff:.1 16:fff:.42 27:fff:0 53:fff:0 66:fff:.28 76:000:.09 94:000:.35 100:000:.55'),
  gradient('bevel', '0:fff:.65 10:fff:0 57:000:0 81:000:.13 100:000:.52', vertical),
  gradient('blue', '0:003c90 41:0058b3 53:00a3ff 66:0072d8 98:0955b1 100:004891'),
  gradient('green', '0:00763b 58:009f59 83:00bb6c 100:00a45b'),
].join('');

// Digit slots are <use> elements. Only their fragment references change.
const segments = [
  'M2 1h14l-3.4 4H5.4Z', 'M17 2v13l-1.7 1.8-2.3-2V6Z', 'M15.3 19.2 17 21v13l-4-4V21Z',
  'M2 35l3.4-4h7.2l3.4 4Z', 'M1 21l1.7-1.8L5 21v9l-4 4Z', 'M1 2l4 4v8.8l-2.3 2L1 15Z',
  'M3.2 18l2.6-2h6.4l2.6 2-2.6 2H5.8Z',
];
const digits = ['012345','12','01346','01236','1256','02356','023456','012','0123456','012356','6']
  .map((keys, digit) => `<path id="pump-d${digit}" d="${[...keys].map(k => segments[k]).join('')}"/>`).join('');

const nozzle = `<g id="pump-nozzle">
  <rect x="0" y="0" width="85" height="235" rx="22" fill="url(#pump-chrome)" stroke="#aaa"/>
  <rect x="3" y="2" width="79" height="230" rx="21" fill="url(#pump-edge)"/>
  <rect x="7" y="8" width="70" height="218" rx="17" fill="url(#pump-pit)" stroke="#777" stroke-width="2"/>
  <path d="M10 118V30Q10 12 28 12H56Q70 12 74 26" fill="none" stroke="#000" stroke-width="6" opacity=".6"/>
  <g fill="none">
    <use href="#pump-hose" x="6" y="4" stroke="#161618" stroke-width="25" opacity=".13"/>
    <use href="#pump-hose" stroke="#080809" stroke-width="23"/>
    <use href="#pump-hose" stroke="url(#pump-rubber)" stroke-width="21"/>
    <path d="M25 214C27 250 55 355 28 358M-5 242Q-9 316 6 347" stroke="#fff" stroke-opacity=".1" stroke-width="2"/>
    <path d="M8 248C6 279 8 321 15 342" stroke="#fff" stroke-opacity=".055" stroke-width="1.4"/>
  </g>
  <path d="M9 208L10 105 49 99 54 174Q54 211 39 213Z" fill="#070707"/>
  <path d="M29 127L44 118 47 174Q48 200 38 200H25Q21 197 24 192H34Q40 190 38 172L34 139Z" fill="url(#pump-rubber)" stroke="#4b4b4b"/>
  <path d="M28 121C21 147 36 162 31 188L38 187C43 159 30 143 40 119" fill="url(#pump-edge)" opacity=".6"/>
  <g transform="rotate(28 44 47)">
    <rect x="33" y="14" width="24" height="75" rx="11" fill="url(#pump-steel)"/>
    <path d="M33 26h24M33 34h24M33 43h24M33 52h24M33 63h24" stroke="#111" stroke-opacity=".58" stroke-width="2"/>
    <path d="M34 27.5h22M34 35.5h22M34 44.5h22M34 53.5h22" stroke="#fff" stroke-opacity=".62"/>
    <path d="M34 23Q43 8 55 22" fill="none" stroke="#fff" stroke-opacity=".42"/>
    <rect x="29" y="58" width="33" height="45" rx="10" fill="currentColor"/>
    <rect x="29" y="58" width="33" height="45" rx="10" fill="url(#pump-coat)"/>
  </g>
  <g transform="rotate(4 6 174)">
    <rect x="-9" y="111" width="30" height="94" rx="8" fill="currentColor" stroke="#000" stroke-opacity=".3"/>
    <rect x="-9" y="111" width="30" height="94" rx="8" fill="url(#pump-coat)"/>
    <rect x="-8" y="201" width="28" height="41" rx="5" fill="url(#pump-steel)" stroke="#3a3a3a"/>
    <path d="M-8 205H20M-8 215H20M-8 233H20M-8 239H20" stroke="#000" stroke-opacity=".35" stroke-width="2"/>
    <path d="M-7 216H19M-7 234H19" stroke="#fff" stroke-opacity=".68"/>
  </g>
  <use href="#pump-grip" fill="currentColor" stroke="currentColor" stroke-width="1.4"/>
  <use href="#pump-grip" fill="url(#pump-bevel)" stroke="#000" stroke-opacity=".2"/>
  <path d="M-12 108 1 79Q5 69 23 71L37 73 19 130-11 127Z" fill="url(#pump-coat)" opacity=".72"/>
  <path d="M-11 107 2 79Q5 71 20 72L27 74 14 114" fill="none" stroke="white" stroke-width="1.6" stroke-opacity=".55"/>
  <path d="M17 133 43 79 52 112V129L41 123Q36 121 31 125Z" fill="#000" opacity=".17"/>
  <path d="M18 132 42 79M45 84 51 111" stroke="white" stroke-opacity=".29" stroke-width="1.2"/>
  <ellipse cx="1" cy="119" rx="15.5" ry="16" fill="currentColor"/>
  <ellipse cx="1" cy="119" rx="15.5" ry="16" fill="url(#pump-bevel)"/>
  <ellipse cx="-1" cy="116" rx="13.5" ry="13" fill="currentColor" stroke="#fff" stroke-opacity=".4"/>
  <ellipse cx="-1" cy="116" rx="13.5" ry="13" fill="url(#pump-coat)" opacity=".55"/>
</g>`;

const fuels = [['GASOLINE_REGULAR', 'gas'], ['ETHANOL', 'ethanol'], ['DIESEL_S10', 'diesel']];
function display(product, label, index) {
  return `<g transform="translate(${54 + 122 * index} 0)">
    <g transform="translate(-4) skewX(-5)" fill="#fff" data-display="${product}">
      <use x="-42" href="#pump-d10" visibility="hidden"/><use x="-21" href="#pump-d10"/>
      <path visibility="hidden" d="M1 31h4v5l-4 4H0l2-5H1Z"/>
      <use x="9" href="#pump-d10"/><use x="30" href="#pump-d10"/>
    </g>
    <text fill="white" y="70" font-size="17.5" text-anchor="middle" font-weight="600">${label}</text>
  </g>`;
}

export function nationalPump(copy) {
  return `<figure class="lp-hero-art" data-through="${copy('through')}" data-stale="${copy('stale')}" data-title="${copy('averages')}">
  <svg class="national-pump" shape-rendering="geometricPrecision" stroke-linejoin="round" stroke-linecap="round" viewBox="0 0 510 728" preserveAspectRatio="xMidYMid meet" aria-hidden="true" focusable="false" xmlns="http://www.w3.org/2000/svg">
    <defs>
      ${paint}${digits}${nozzle}
      <radialGradient id="pump-shadow"><stop stop-opacity=".5"/><stop offset=".73" stop-opacity=".23"/><stop offset="1" stop-opacity="0"/></radialGradient>
      <path id="pump-hose" d="M29 196C29 251 65 367 26 367C0 367-4 292 2 223" fill="none"/>
      <path id="pump-grip" d="M-13 105 0 78Q5 66 25 68Q44 68 46 82L53 113Q55 121 52 132L41 125Q37 123 32 128L21 137Q17 141 8 141Q-14 142-14 125Z"/>
      <path id="pump-frame" d="M30 145Q31 110 63 107L389 85Q432 82 432 121L430 204Q429 245 392 246L55 257Q24 258 26 226Z"/>
      <path id="pump-face" d="M1 647 33 127Q38 26 125 19L349 2Q443-3 442 99L440 658Q419 669 351 668L62 666Q14 665 1 647Z"/>
      <path id="pump-body" d="M1 647 33 127Q38 26 125 19L349 2Q403-2 445 27C489 53 501 79 502 129L505 641Q472 664 402 668L60 667Q13 664 1 647Z"/>
      <clipPath id="pump-shell"><use href="#pump-body"/></clipPath>
    </defs>
    <ellipse cx="254" cy="713" rx="301" ry="20" fill="url(#pump-shadow)"/>
    <ellipse cx="243" cy="717" rx="260" ry="11" fill="url(#pump-shadow)"/>
    <g clip-path="url(#pump-shell)">
      <path fill="url(#pump-side)" d="M298 0h209v678H298z"/>
      <use href="#pump-face" fill="url(#pump-front)"/>
      <use href="#pump-face" fill="url(#pump-crown)" stroke="white" stroke-width="1.4"/>
      <path d="M36 126Q42 31 123 23L348 6Q434-1 436 98L435 637" fill="none" stroke="#fff" stroke-width="3.5" opacity=".48"/>
      <path fill="url(#pump-green)" d="M295 671C390 663 380 537 507 410V472C408 564 412 646 341 671Z"/>
      <path fill="url(#pump-blue)" d="M349 670C416 644 416 568 508 479V661L417 677Z"/>
    </g>
    <use href="#pump-body" fill="none" stroke="url(#pump-rim)" stroke-width="1.45"/>
    <g transform="matrix(.064 -.004 -.002 .064 181 17)"><defs>${logo}</g>
    <g id="pump-display">
      <use href="#pump-frame" x="1" y="5" opacity=".12"/>
      <use href="#pump-frame" y="2" opacity=".19"/>
      <use href="#pump-frame" fill="url(#pump-edge)" stroke="#858585"/>
      <path d="M33 144Q35 112 64 110L390 89Q428 86 428 120L426 205Q424 240 391 241L56 252Q27 254 30 224Z" fill="url(#pump-glass)" stroke="url(#pump-steel)" stroke-width="5"/>
      <path d="M43 229 48 143Q50 125 67 124L400 104 414 94 64 116Q36 118 36 152L33 219Q32 246 61 246L66 131 50 139Z" fill="#fff" opacity=".1"/>
      <g transform="matrix(1 -.05 -.025 1 55 150)">
        <path d="M116 0v73M237 0v73" stroke="#fff" stroke-opacity=".23"/>
        ${fuels.map(([id, key], i) => display(id, copy(key), i)).join('')}
      </g>
    </g>
    <g transform="matrix(1 -.028 -.055 1 60 276)">
      <g fill="#000" opacity=".16">
        <rect x="5" y="12" width="84" height="225" rx="22"/><rect x="124" y="12" width="84" height="225" rx="22"/><rect x="243" y="12" width="84" height="225" rx="22"/>
      </g>
      <use href="#pump-nozzle" color="#0094ff"/>
      <use href="#pump-nozzle" color="#00c477" transform="translate(118) scale(1.02 1.017)"/>
      <use href="#pump-nozzle" color="#ffda00" transform="translate(237) scale(1.04 1.034)"/>
    </g>
    <path d="M1 647Q15 664 67 664L371 666Q451 665 505 640L506 693Q506 699 497 702Q451 722 371 721L38 720Q1 720 1 706Z" fill="url(#pump-chrome)" stroke="#575757" stroke-width="1.4"/>
    <path d="M2 648Q15 665 67 665L371 667Q451 666 504 641" fill="none" stroke="#fff" stroke-width="1.8" opacity=".83"/>
    <path d="M6 713Q14 718 50 717L371 718Q450 719 501 699" fill="none" stroke="#282828" stroke-width="2.4"/>
  </svg>
  <dl class="sr-only">${fuels.map(([id, key]) => `<dt>${copy(key + 'Name')}</dt><dd data-national="${id}">—</dd>`).join('')}</dl>
  <figcaption aria-live="polite"><span>${copy('unavailable')}</span><a hidden rel="noreferrer">ANP</a><span></span></figcaption>
</figure>`;
}
