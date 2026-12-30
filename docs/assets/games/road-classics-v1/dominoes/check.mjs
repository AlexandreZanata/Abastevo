// Proves the position of index.html, draws the page again and proves that the delivered picture is that page. node check.mjs
import {readFileSync as read,mkdirSync} from 'node:fs';
import {join} from 'node:path';
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
const here=import.meta.dirname,png=join(here,'../screens/5-domino.png'),src=read(join(here,'index.html'),'utf8');
const block=src.match(/<script id="position">([\s\S]*?)<\/script>/)[1];
const {P,layout,ends,fits,mark}=new Function(block+';return{P,layout,ends,fits,mark}')();
let bad=0;const ok=(c,t)=>{console.log((c?'ok   ':'FAIL ')+t);if(!c)bad++};
const key=t=>[...t].sort().join('-'),parse=s=>s.split('-').map(Number),same=(a,b)=>JSON.stringify([...a].sort())===JSON.stringify([...b].sort());
const set=[];for(let a=0;a<7;a++)for(let b=a;b<7;b++)set.push(a+'-'+b);

// 1. the 28 tiles
const R=P.record,deal=[...R.you,...R.phone,...R.pile].map(s=>key(parse(s)));
ok(same(deal,set)&&R.you.length===7&&R.phone.length===7&&R.pile.length===14,'deal is the whole double-six set: 7 + 7 + 14');
const seen=[...P.chain,...P.you,...P.phone].map(key);
ok(new Set(seen).size===seen.length&&seen.every(k=>set.includes(k)),`${seen.length} tiles on the screen, all different and real`);
ok(P.chain.length+P.you.length+P.phone.length+P.pile===28,`chain ${P.chain.length} + you ${P.you.length} + phone ${P.phone.length} + pile ${P.pile} = 28`);

// 2. the chain
ok(P.chain.every((t,i)=>!i||P.chain[i-1][1]===t[0]),'neighbours match: '+P.chain.map(t=>t.join('')).join(' '));
ok(P.chain[P.start][0]===P.chain[P.start][1],'the chain starts at a double: '+P.chain[P.start].join('-'));

// 3. replay of the round
const hand={you:R.you.map(s=>key(parse(s))),phone:R.phone.map(s=>key(parse(s)))},pile=R.pile.map(s=>key(parse(s))),count={you:{play:0,draw:0},phone:{play:0,draw:0}};
let line=[],turn=null,start=0,fault='';const open=k=>parse(k).some(n=>n===line[0][0]||n===line.at(-1)[1]);
R.moves.forEach((m,n)=>{if(fault)return;const [who,what,side]=m.split(' '),h=hand[who],no=t=>fault=`move ${n+1} "${m}": ${t}`;
 if(!n){const top=Math.max(...[...hand.you,...hand.phone].map(parse).filter(t=>t[0]===t[1]).map(t=>t[0]));
  if(what!==`${top}-${top}`||!h.includes(what))return no('the highest double must open');line=[parse(what)];h.splice(h.indexOf(what),1);count[who].play++;turn=who==='you'?'phone':'you';return}
 if(who!==turn)return no('out of turn');
 if(what==='draw'){if(h.some(open))return no('draws with a tile that fits');if(!pile.length)return no('empty pile');h.push(pile.shift());count[who].draw++;return}
 const k=key(parse(what));if(!h.includes(k))return no('does not hold it');let t=parse(k);
 if(side==='left'){const e=line[0][0];if(!t.includes(e))return no('does not fit');line.unshift(t[1]===e?t:[t[1],t[0]]);start++}
 else{const e=line.at(-1)[1];if(!t.includes(e))return no('does not fit');line.push(t[0]===e?t:[t[1],t[0]])}
 h.splice(h.indexOf(k),1);count[who].play++;if(!h.length)return no('the round is over');turn=who==='you'?'phone':'you'});
ok(!fault,fault||`${R.moves.length} moves replayed, all legal`);
ok(JSON.stringify(line)===JSON.stringify(P.chain)&&start===P.start,'the replay ends at the chain of the screen');
ok(same(hand.you,P.you.map(key))&&same(hand.phone,P.phone.map(key))&&pile.length===P.pile,'the replay ends at the hands and the pile of the screen');
ok(turn==='you'&&P.you.some(t=>fits(P,t).length),'it is the turn of the player, who can play, so Comprar is off');
for(const w of['you','phone'])ok(P[w].length===7+count[w].draw-count[w].play,`${w}: 7 + ${count[w].draw} drawn - ${count[w].play} played = ${P[w].length}`);

// 4. places on the table
const {tiles,free}=layout(P),half=t=>t.w>t.h?[[t.x+.5,t.y+.5,t.a],[t.x+1.5,t.y+.5,t.b]]:[[t.x+.5,t.y+.5,t.a],[t.x+.5,t.y+1.5,t.b]];
const gap=(p,q)=>Math.max(p.x-q.x-q.w,q.x-p.x-p.w,p.y-q.y-q.h,q.y-p.y-p.h),mid=t=>t.a===t.b?[[t.x+t.w/2,t.y+t.h/2,t.a]]:half(t);
ok(tiles.every((t,i)=>!i||mid(t).some(([x,y,n])=>mid(tiles[i-1]).some(([u,v,m])=>n===m&&Math.abs(x-u)+Math.abs(y-v)===1))),'every joint: equal halves lie side by side');
let near=9;const every=[...tiles,...free];for(let i=0;i<every.length;i++)for(let j=i+1;j<every.length;j++){const next=j<tiles.length?j===i+1:(i===0&&every[j].side==='left')||(i===tiles.length-1&&every[j].side==='right');if(!next)near=Math.min(near,gap(every[i],every[j]))
 else if(gap(every[i],every[j])!==0)near=-1}
// a tile that turns lies along the long side of the one before; only tiles two apart round a double may come this close
ok(near>=.5,`tiles that are not neighbours keep ${near} half tiles apart`);
const S=+src.match(/const S=(\d+)/)[1],cx=+src.match(/CX=(\d+)/)[1],cy=+src.match(/CY=(\d+)/)[1];
const x0=cx+S*Math.min(...every.map(t=>t.x)),x1=cx+S*Math.max(...every.map(t=>t.x+t.w)),PLACE=+src.match(/const PLACE=(\d+)/)[1];
// a free place is taller than its tile: measure what is drawn
const drawn=[...tiles.map(t=>[cx+S*t.x,cy+S*t.y,S*t.w,S*t.h]),...free.map(f=>[cx+S*f.x+4,cy+S*(f.y+f.h/2)-PLACE/2,S*f.w-8,PLACE])],y0=Math.min(...drawn.map(r=>r[1])),y1=Math.max(...drawn.map(r=>r[1]+r[3]));
const hit=(p,q)=>p[0]<q[0]+q[2]&&q[0]<p[0]+p[2]&&p[1]<q[1]+q[3]&&q[1]<p[1]+p[3];
ok(!drawn.some((r,i)=>drawn.some((s,j)=>i<j&&hit(r,s))),'no tile or free place lies over another');
// the ink of "Celular com 3 pedras" ends at 109 and the ink of "Sua vez." starts at 360
ok(x0>=24&&x1<=388&&y0>=112&&y1<=356,`chain and free places inside the table: x ${x0}..${x1} of 412, y ${y0}..${y1}`);

// 5. points of closed rounds
const sum=w=>P.rounds.filter(r=>r[0]===w).reduce((a,r)=>a+r[1],0);
ok(P.rounds.every(r=>r[1]>0&&r[1]<=168)&&sum('you')<P.goal&&sum('phone')<P.goal,`points ${sum('you')} x ${sum('phone')} from ${P.rounds.length} closed rounds, nobody at ${P.goal} yet`);

// 6. the picture
const play=set.filter(k=>P.you.map(key).includes(k)&&parse(k).some(n=>ends(P).includes(n)));
const again=join(here,'work/check.png');mkdirSync(join(here,'work'),{recursive:true});
const log=execFileSync(process.env.PYTHON || 'python3',[join(here,'../kit/shot.py'),join(here,'index.html'),again],{encoding:'utf8'}),D=JSON.parse(log.match(/DRAWN (\{.*\})/)[1]),words=['Nenhuma pedra serve','Uma pedra serve','Duas pedras servem','Três pedras servem','Quatro pedras servem','Cinco pedras servem','Seis pedras servem','Sete pedras servem'];
ok(D.mark===mark(P),'the page draws this position: '+D.mark);
ok(same(D.raised.map(s=>key(parse(s))),play),`raised with a green edge = the tiles that fit ${ends(P).join(' or ')}: ${play.join(', ')}`);
ok(same(D.free,ends(P)),'the green places show the two open ends: '+D.free.join(', '));
ok(D.text===`Sua vez. ${words[play.length]}.`,'text: '+D.text);
ok(JSON.stringify(D.cells)===JSON.stringify([sum('you'),sum('phone'),P.pile]),'cells: '+D.cells.join(', '));
const pips=[...P.chain,...P.you].flat().reduce((a,b)=>a+b,0);
ok(D.pips===pips&&D.faces===P.chain.length+P.you.length&&D.backs===P.phone.length,`${D.faces} open tiles with ${D.pips} pips, ${D.backs} closed tiles`);
ok(!/PAGE ERROR|OVERFLOW/.test(log)&&D.cut===0,'page without errors, nothing past the edge');
ok(D.touch.every(n=>n>=48),`every place to touch is 48 px or more: smallest ${Math.min(...D.touch)}`);
const b=read(png),sha=f=>createHash('sha256').update(read(f)).digest('hex');
ok(b.readUInt32BE(16)===1082&&b.readUInt32BE(20)===2402,'5-domino.png is 1082 x 2402');
ok(sha(png)===sha(again),'5-domino.png is the page drawn again, byte for byte: sha256 '+sha(png).slice(0,16));
console.log(bad?`${bad} FAILED`:'ALL PASS');process.exit(bad?1:0);
