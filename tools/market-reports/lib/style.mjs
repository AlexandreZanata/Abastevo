// One stylesheet for the preview and the A4 sheet. Sizes are in rem, so print
// only changes the root size. Page text comes from the validated month.

const FONT = /^data:font\/woff2;base64,[A-Za-z0-9+/]+={0,2}$/;

/** @param {{ family: string, weight: string, data: string }[]} fonts */
function faces(fonts) {
  return fonts.map(({ family, weight, data }) => {
    if (!/^[A-Za-z0-9 ]+$/.test(family) || !/^\d{3} \d{3}$/.test(weight) || !FONT.test(data)) throw new TypeError('Invalid report font');
    return `@font-face{font-family:'${family}';font-weight:${weight};font-style:normal;src:url(${data}) format('woff2')}`;
  }).join('\n');
}

/** @param {{ fonts: { family: string, weight: string, data: string }[], header: string, footer: string }} options */
export const stylesheet = ({ fonts, header, footer }) => `${faces(fonts)}
:root { --ink:#0c1210; --muted:#47514d; --line:#cdd5d1; --rule:#8b9691; --soft:#f3f6f4; --mark:#12734b; --track:#dde5e1;
  --display:'Manrope',system-ui,sans-serif; --sans:'Source Sans 3',system-ui,sans-serif; }
*,*::before,*::after { box-sizing:border-box; }
html { font-size:100%; -webkit-text-size-adjust:100%; }
body { margin:0; background:#fff; color:var(--ink); font:400 1rem/1.5 var(--sans); overflow-wrap:break-word; print-color-adjust:exact; -webkit-print-color-adjust:exact; }
.wrap { max-width:72rem; margin-inline:auto; padding-inline:clamp(1rem,4vw,2rem); padding-inline:round(nearest, clamp(1rem,4vw,2rem), 1px); }
h1,h2,h3,figcaption { font-family:var(--display); line-height:1.15; letter-spacing:-.025em; margin:0; text-wrap:balance; }
h1 { font-size:clamp(1.875rem,1.3rem + 2.4vw,2.75rem); font-weight:800; }
h2 { font-size:clamp(1.375rem,1.1rem + 1vw,1.75rem); font-weight:800; }
h3,figcaption { font-size:1.0625rem; font-weight:700; letter-spacing:-.015em; }
p { margin:.5rem 0 0; max-width:46rem; }
a { color:inherit; text-underline-offset:.15em; }
:focus-visible { outline:3px solid var(--ink); outline-offset:3px; }
.skip { position:absolute; left:1rem; top:-6rem; z-index:3; padding:.75rem 1rem; background:#fff; color:#000; font-weight:700; }
.skip:focus { top:.5rem; }
.band { background:#000; color:#fff; }
.band .wrap { display:flex; flex-wrap:wrap; align-items:center; align-content:center; gap:.5rem; min-height:4rem; font:700 1.0625rem var(--display); }
.band img { display:block; }
.band .mark { width:1.75rem; height:1.75rem; }
.band .word { height:.95rem; width:auto; }
.band span { margin-left:.375rem; padding-left:.875rem; border-left:1px solid #6d7773; }
main { padding-block:2rem 3rem; }
section + section,.intro + section { margin-top:3.25rem; }
.lead { font-size:1.1875rem; font-weight:600; line-height:1.35; max-width:none; text-wrap:balance; }
.when,.note,.gap,caption small { color:var(--muted); }
.when { margin-top:.25rem; }
.note { font-size:.9375rem; }
.jump { margin-top:1.25rem; }
.jump ul,.files ul { display:flex; flex-wrap:wrap; gap:.5rem; list-style:none; margin:0; padding:0; }
.jump a,.files a { display:inline-flex; align-items:center; min-height:44px; padding:.5rem .875rem; border:1px solid var(--rule); border-radius:.625rem; font-weight:600; text-decoration:none; }
.jump a:hover,.files a:hover { background:var(--soft); }
.files { margin-top:1rem; padding-top:1rem; border-top:1px solid var(--line); }
.files h2 { font-size:1rem; margin-bottom:.625rem; }
.cards { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:1.5rem 0; margin:1.75rem 0; padding:1.25rem 0; border-block:2px solid var(--ink); }
.cards > div { padding-inline:1.25rem; border-left:1px solid var(--line); }
.cards > div:first-child { padding-left:0; border-left:0; }
.cards .label { margin:0; font:600 .9375rem/1.3 var(--sans); color:var(--muted); }
.cards .city { margin:.375rem 0 0; font:700 1.125rem/1.25 var(--display); letter-spacing:-.015em; }
.cards .value { margin:.25rem 0 0; font:800 2.25rem/1.1 var(--display); letter-spacing:-.04em; }
.cards .value small { display:block; margin-top:.125rem; font:600 .9375rem/1.3 var(--sans); letter-spacing:0; }
.cards .why { font-size:.9375rem; line-height:1.4; }
/* The white end moves with the content and uncovers a shadow where columns hide.
   The shadow is one pixel smaller, because dense screens round each edge apart. */
.scroll { overflow-x:auto; margin-top:1rem; container-type:inline-size;
  background:linear-gradient(to left,#fff 40%,#fff0) right/3rem 100% local,
    linear-gradient(to left,#0c121038,#0c121000) right 1px top 1px/.75rem calc(100% - 2px) scroll; background-repeat:no-repeat; }
table { width:100%; border-collapse:collapse; font-size:1rem; line-height:1.3; font-variant-numeric:tabular-nums; }
caption { text-align:left; padding-bottom:.625rem; font:700 1.0625rem/1.3 var(--display); letter-spacing:-.015em; }
caption > span { position:sticky; left:0; display:inline-block; max-width:100cqi; }
.ranks caption > span { max-width:none; }
caption .hint { display:var(--slides,none); }
caption small { display:block; margin-top:.2rem; font:400 .9375rem/1.4 var(--sans); letter-spacing:0; }
th,td { padding:.5rem .625rem; text-align:right; vertical-align:top; font-weight:400; border-bottom:1px solid var(--line); }
thead th { vertical-align:bottom; font-weight:700; border-bottom:1.5px solid var(--ink); }
thead tr.units th { padding-top:.125rem; font-weight:600; font-size:.875em; color:var(--muted); }
thead tr.cities .start { border-bottom:0; padding-bottom:.125rem; }
tr:not(.units) > th:first-child { text-align:left; padding-left:0 !important; }
tbody th,tfoot th { font-weight:600; }
th small { display:block; font-weight:400; font-size:.875em; color:var(--muted); }
tfoot :is(th,td) { background:var(--soft); }
tfoot tr:last-child :is(th,td) { font-weight:700; border-bottom:1.5px solid var(--ink); }
tfoot tr > th:first-child { padding-left:.375rem !important; }
.start { border-left:1px solid var(--line); }
.none { color:var(--muted); font-style:italic; }
.bar { display:block; height:.3rem; margin-top:.2rem; background:var(--track); }
.bar i { display:block; height:100%; background:var(--mark); }
/* Widths leave room for 9.999.999 in bold, so no number continues below. */
.wide { table-layout:fixed; }
.wide :is(th,td) { padding-inline:var(--pad); }
.wide td { white-space:nowrap; }
.wide tr:not(.units) > th:first-child { width:var(--names); }
@container (min-width:39rem) { .wide.series tr:not(.units) > th:first-child { width:9.25rem; } }
.n2 { min-width:32.5rem; } .n3 { min-width:43rem; } .n4 { min-width:56.5rem; } .n5 { min-width:68rem; }
/* The least width of a table is the names plus one step for each city. */
.wide { --names:8.5rem; --pad:.5rem; } .n5:not(.series) { --names:8rem; }
.series.n2 { min-width:20rem; } .series.n3 { min-width:26.5rem; } .series.n4 { min-width:32.5rem; } .series.n5 { min-width:38.5rem; }
@container (min-width:43rem) { .wide:is(.n2,.n3) tr:not(.units) > th:first-child { width:20%; } }
@media screen {
  .wide tr:not(.units) > th:first-child { position:sticky; left:0; z-index:1; background:#fff; }
  /* A table that slides rests on a whole city (or subcolumn on narrow phones),
     so no number is half hidden under the names or sliced at the right edge. */
  .scroll { scroll-snap-type:x mandatory; }
  .wide thead th { scroll-margin-left:var(--names); }
  .wide thead tr:first-child th + th { scroll-snap-align:start; }
  /* The name of a city, or a note in place of its two numbers, stays in whichever half is on screen. */
  .cities .start > span,.wide td[colspan] > .none { position:sticky; right:var(--pad); display:inline-block; max-width:min(100%,100cqi - var(--names) - 2*var(--pad)); white-space:normal; }
  @container (max-width:20.49rem) {
    .n2:not(.series) { --slides:block; width:calc(var(--names) + 4 * (100cqi - var(--names))); min-width:0; }
    .n4:not(.series) { --slides:block; width:calc(var(--names) + 8 * (100cqi - var(--names))); min-width:0; }
    :is(.n2,.n4):not(.series) .units th { scroll-snap-align:start; }
    .series.n3 { --slides:block; width:calc(var(--names) + 3 * (100cqi - var(--names))); min-width:0; }
    .series.n4 { --slides:block; width:calc(var(--names) + 4 * (100cqi - var(--names))); min-width:0; }
    .series.n5 { --slides:block; width:calc(var(--names) + 5 * (100cqi - var(--names))); min-width:0; }
  }
  @container (max-width:19.99rem) {
    .n3:not(.series) { --slides:block; width:calc(var(--names) + 6 * (100cqi - var(--names))); min-width:0; }
    .n5:not(.series) { --slides:block; width:calc(var(--names) + 10 * (100cqi - var(--names))); min-width:0; }
    :is(.n3,.n5):not(.series) .units th { scroll-snap-align:start; }
    .series.n2 { --slides:block; width:calc(var(--names) + 2 * (100cqi - var(--names))); min-width:0; }
  }
  @container (min-width:20.5rem) and (max-width:32.49rem) {
    .n2:not(.series) { --slides:block; width:calc(var(--names) + 2 * (100cqi - var(--names))); min-width:0; }
    .n4:not(.series) { --slides:block; width:calc(var(--names) + 4 * (100cqi - var(--names))); min-width:0; }
  }
  @container (min-width:20rem) and (max-width:31.49rem) { .n3:not(.series) { --slides:block; width:calc(var(--names) + 3 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:31.5rem) and (max-width:42.99rem) { .n3:not(.series) { --slides:block; width:calc(var(--names) + 1.5 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:32.5rem) and (max-width:44.49rem) { .n4:not(.series) { --slides:block; width:calc(var(--names) + 2 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:44.5rem) and (max-width:56.49rem) { .n4:not(.series) { --slides:block; width:calc(var(--names) + 4 / 3 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:20rem) and (max-width:31.99rem) { .n5:not(.series) { --slides:block; width:calc(var(--names) + 5 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:32rem) and (max-width:43.99rem) { .n5:not(.series) { --slides:block; width:calc(var(--names) + 2.5 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:44rem) and (max-width:55.99rem) { .n5:not(.series) { --slides:block; width:calc(var(--names) + 5 / 3 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:56rem) and (max-width:67.99rem) { .n5:not(.series) { --slides:block; width:calc(var(--names) + 1.25 * (100cqi - var(--names))); min-width:0; } }
  @container (min-width:20.5rem) and (max-width:26.49rem) {
    .series.n3 { --slides:block; width:calc(var(--names) + 1.5 * (100cqi - var(--names))); min-width:0; }
    .series.n4 { --slides:block; width:calc(var(--names) + 2 * (100cqi - var(--names))); min-width:0; }
    .series.n5 { --slides:block; width:calc(var(--names) + 2.5 * (100cqi - var(--names))); min-width:0; }
  }
  @container (min-width:26.5rem) and (max-width:32.49rem) {
    .series.n4 { --slides:block; width:calc(var(--names) + 4 / 3 * (100cqi - var(--names))); min-width:0; }
    .series.n5 { --slides:block; width:calc(var(--names) + 5 / 3 * (100cqi - var(--names))); min-width:0; }
  }
  @container (min-width:32.5rem) and (max-width:38.49rem) { .series.n5 { --slides:block; width:calc(var(--names) + 1.25 * (100cqi - var(--names))); min-width:0; } }
  .wide tr:not(.units) > th:first-child::after { content:""; display:var(--slides,none); position:absolute; top:0; bottom:0; left:100%; width:.375rem;
    background:linear-gradient(to right,#0c12101f,#0c121000); }
  .wide tfoot tr > th:first-child { background:var(--soft); }
}
.panels { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,19rem),1fr)); gap:1.5rem 2rem; margin-top:1.25rem; }
.panel { margin:0; max-width:32rem; }
.panel svg { display:block; width:100%; height:auto; margin-top:.375rem; overflow:visible; }
.panel text { font:500 11px var(--sans); fill:var(--muted); }
.panel .end { font-weight:700; font-size:12px; fill:var(--ink); paint-order:stroke; stroke:#fff; stroke-width:4px; stroke-linejoin:round; }
.panel path { fill:none; stroke:var(--line); }
.panel .zero { stroke:var(--rule); }
.panel .line { stroke:var(--ink); stroke-width:2; stroke-linejoin:round; stroke-linecap:round; }
.panel circle { fill:var(--ink); }
.panel .tip { stroke:#fff; stroke-width:1.5; }
.ranks { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,24rem),1fr)); gap:2rem; margin-top:1rem; }
.ranks table { font-size:.9375rem; }
.ranks :is(th,td) { padding:.3125rem .375rem; }
.ranks .pos { width:1.75rem; padding-left:0; text-align:left; color:var(--muted); }
.ranks :is(tbody,thead) th:nth-child(2) { text-align:left; overflow-wrap:anywhere; }
.ranks tfoot th { overflow-wrap:anywhere; }
.method { border-top:2px solid var(--ink); padding-top:1.5rem; }
.method h3 { margin-top:1.25rem; }
.method ul { margin:.5rem 0 0; padding-left:1.125rem; max-width:46rem; }
.method li + li { margin-top:.375rem; }
.url { overflow-wrap:anywhere; }
/* Fixed columns: a tie of two models must not squeeze the other cells. */
.profile { table-layout:fixed; }
.profile th:nth-child(1) { width:31.5%; } .profile th:nth-child(2) { width:17.5%; } .profile th:nth-child(3) { width:20%; }
@media screen and (max-width:60rem) {
  .profile th:nth-child(1) { width:28%; } .profile th:nth-child(2) { width:20%; } .profile th:nth-child(3) { width:22%; }
  /* Room for a long word such as Rondonópolis above one column of numbers. */
  .series thead th { font-size:.8125em; letter-spacing:-.02em; } .series thead small { font-size:1em; }
}
.profile :is(th,td) { padding-inline:.375rem; } .profile :is(th,td):last-child { padding-right:0; }
.profile td { text-align:left; }
.profile thead th { text-align:left; }
.limits { margin-top:1.5rem; padding:1rem 1.25rem; background:var(--soft); border-left:4px solid var(--ink); }
.limits p { max-width:none; }
.limits p:first-child { margin-top:0; }
@media (max-width:47.99rem) {
  .cards { grid-template-columns:minmax(0,1fr); gap:1.25rem; }
  .cards > div { padding:0; border:0; }
  .cards > div + div { padding-top:1.25rem; border-top:1px solid var(--line); }
  .wide tr:not(.units) > th:first-child { border-right:1px solid var(--line); }
}
@media (forced-colors:active) {
  .band { forced-color-adjust:none; }
  .bar i { forced-color-adjust:none; background:CanvasText; }
  .bar { border:1px solid GrayText; }
  .scroll { background:none; }
  .panel text,.panel .end,.panel circle { fill:CanvasText; }
  .panel .end { stroke:Canvas; }
  .panel path { stroke:GrayText; }
  .panel .line { stroke:CanvasText; }
  .panel .tip { stroke:Canvas; }
}
@media screen and (max-width:47.99rem) {
  /* One block for each city, so no key number hides behind a scroll. */
  .cities-list thead { position:absolute; width:1px; height:1px; overflow:hidden; clip-path:inset(50%); }
  .cities-list,.cities-list :is(caption,tbody,tr,th,td) { display:block; }
  .cities-list tr { padding:.75rem 0; border-bottom:1px solid var(--line); }
  .cities-list tbody :is(th,td) { padding:0; border:0; }
  .cities-list tbody th { margin-bottom:.25rem; font:700 1.0625rem/1.3 var(--display); }
  .cities-list th { width:auto !important; }
  .cities-list td { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,1.1fr); gap:0 .75rem; padding-block:.1875rem !important; text-align:right !important; }
  .cities-list td::before { content:attr(data-label); text-align:left; color:var(--muted); }
  .cities-list .bar { grid-column:2; }
}
@media screen and (max-width:21rem) {
  /* Give long model codes such as ACTROS4844K8X4 room to stay on one line at
     320 to 324 pixels (and 640 pixels with twice the default letter size). */
  .ranks :is(th,td) { padding-inline:.25rem; }
  .ranks .pos { width:1.25rem; }
}
@media screen and (max-width:19.99rem) {
  /* A phone zoomed to 200% has 160 to 215 pixels. The letters shrink a little
     before a word or a number is cut, and a model gets a line for its name. */
  .wrap { padding-inline:.5rem; }
  h1 { font-size:min(1.875rem,14.5vw); }
  .cards .value { font-size:min(2.25rem,17vw); }
  .cities-list td { font-size:min(1rem,9vw); }
  .cities-list.profile td { grid-template-columns:minmax(0,1fr); text-align:left !important; }
  .wide,.wide.n5:not(.series) { --names:54cqi; --pad:.25rem; font-size:min(1rem,8cqi); }
  .wide tfoot tr > th:first-child { padding-left:.125rem !important; }
  .cities .start { font-size:.8125em; letter-spacing:-.02em; } .cities small { font-size:1em; }
  .ranks table { font-size:min(.9375rem,8.5vw); }
  .ranks :is(table,caption,thead,tbody,tfoot) { display:block; }
  .ranks tr { display:grid; grid-template-columns:1.25rem minmax(0,1fr) 4.6em; column-gap:.5rem; padding-block:.3125rem; border-bottom:1px solid var(--line); }
  .ranks :is(th,td) { padding:0; border:0 !important; }
  .ranks :is(thead,tbody) th:nth-child(2) { grid-column:2 / -1; }
  .ranks :is(:is(thead,tbody) :nth-child(3),tfoot :nth-child(2)) { grid-column:1 / 3; }
  .ranks :is(tfoot th,[colspan='4']) { grid-column:1 / -1; }
  .ranks thead tr,.ranks tfoot tr:last-child { border-bottom:1.5px solid var(--ink); }
  .ranks tfoot tr { background:var(--soft); } .ranks tfoot :is(th,td) { background:none; }
}
@page { size:A4; margin:19mm 14mm 17mm;
  @top-left { content:"${header}"; font:600 8pt 'Source Sans 3',sans-serif; color:#47514d; }
  @bottom-left { content:"${footer}"; font:400 8pt 'Source Sans 3',sans-serif; color:#47514d; }
  @bottom-right { content:"Página " counter(page) " de " counter(pages); font:600 8pt 'Source Sans 3',sans-serif; color:#0c1210; } }
@page :first { margin-top:12mm; @top-left { content:none; } }
@media print {
  html { font-size:9.6pt; }
  .wrap { max-width:none; padding-inline:0; }
  .skip,.jump,.files { display:none; }
  .band { border-radius:.5rem; }
  .band .wrap { min-height:2.75rem; padding-inline:1rem; }
  main { padding-block:.875rem 0; }
  .cards { margin:.875rem 0; padding:.75rem 0; }
  .limits { margin-top:.75rem; padding:.5rem 1rem; line-height:1.4; }
  .limits p + p { margin-top:.25rem; }
  /* The first sheet must hold five cities with the longest names. */
  #resumo .scroll { margin-top:.75rem; }
  #resumo :is(th,td) { padding-block:.25rem; }
  #resumo caption { padding-bottom:.25rem; }
  h1 { font-size:2.375rem; }
  h2 { font-size:1.625rem; }
  h1,h2,h3,caption,figcaption { break-after:avoid; }
  p,li { orphans:3; widows:3; }
  .cards .value { font-size:2.125rem; }
  section + section { margin-top:2.25rem; }
  .sheet { break-before:page; margin-top:0 !important; }
  .scroll { overflow:visible; background:none; }
  .wide,.wide.series { min-width:0; }
  caption .hint { display:none !important; }
  .wide.n5 { font-size:.9rem; }
  .wide.n5 :is(th,td) { padding-inline:.25rem; }
  .wide :is(th,td) { padding-block:.3rem; }
  #evolucao :is(.n4,.n5) :is(th,td) { padding-block:.2rem; }
  .bar { height:.25rem; margin-top:.125rem; }
  thead { display:table-header-group; }
  tfoot { display:table-row-group; }
  tr,.panel,.cards,.limits,.method,.ranks > div { break-inside:avoid; }
  table:not(.long) { break-inside:avoid; }
  tfoot tr { break-before:avoid; }
  .dense :is(td,th) { padding-block:.1rem !important; }
  .dense .bar { margin-top:0; }
  .panels { grid-template-columns:repeat(2,minmax(0,1fr)); gap:.75rem 1.75rem; }
  .ranks { grid-template-columns:repeat(2,minmax(0,1fr)); gap:1.5rem 1.75rem; }
  .ranks table { font-size:.9rem; }
  a { text-decoration:none; }
}`;
