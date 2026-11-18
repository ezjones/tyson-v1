import * as THREE from "./vendor/three/three.module.min.js";
import { newRenderer, track, disposeIn } from "./gl.js";
import { reselect } from "./live.js";

export function start(data, live) {
const SNAP = data.SNAP, BOARD = data.BOARD, STEPS = data.STEPS, JOBS = data.JOBS, BRAIN = data.BRAIN, NEEDS = data.NEEDS;
const $=s=>document.querySelector(s);
const esc=s=>String(s).replace(/[&<>"]/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"}[c]));
const RM=matchMedia('(prefers-reduced-motion:reduce)').matches;
const HAS3=typeof THREE!=='undefined';
const SK=new WeakMap(),CAMS={}; /* SK: the input key a 3D canvas was built from; CAMS: the world's camera, kept across rebuilds */

/* our mark: three arcs of a loop */
const MARK=(s,sw=2.2)=>`<svg width="${s}" height="${s}" viewBox="0 0 40 40" fill="none" stroke="#d7e4e7" stroke-width="${sw}" stroke-linecap="round" aria-hidden="true"><g style="transform-origin:20px 20px;animation:spin 14s linear infinite"><path d="M20 4a16 16 0 0 1 13.9 8"/><path d="M35.6 24A16 16 0 0 1 24 35.4"/><path d="M16 35.4A16 16 0 0 1 4.4 24"/></g><circle cx="20" cy="20" r="3" fill="#a8efdf" stroke="none"/></svg>`;
$('#mark').innerHTML=MARK(26);$('#mark-big').innerHTML=MARK(78,1.6);

const GL={
 orbit:'<circle cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" stroke-opacity=".25"/><circle class="spinr" cx="12" cy="12" r="5.6" fill="none" stroke="currentColor" stroke-width=".9" stroke-dasharray="1.5 2.5"/><g class="spin"><circle cx="12" cy="2.5" r="1.7" fill="currentColor"/></g><circle cx="12" cy="12" r="1.3" fill="currentColor"/>',
 sweep:'<circle cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" stroke-opacity=".35"/><circle cx="12" cy="12" r="5" fill="none" stroke="currentColor" stroke-opacity=".2"/><g class="spin"><path d="M12 12 12 2.5A9.5 9.5 0 0 1 20.2 7.2Z" fill="currentColor" fill-opacity=".3"/><line x1="12" y1="12" x2="12" y2="2.5" stroke="currentColor"/></g><circle class="blip" cx="16.5" cy="8" r="1" fill="currentColor"/>',
 pulse:'<circle cx="12" cy="12" r="2.6" fill="currentColor"/><circle class="ring" cx="12" cy="12" r="2.6" fill="none" stroke="currentColor"/><circle class="ring r2" cx="12" cy="12" r="2.6" fill="none" stroke="currentColor"/>',
 drift:'<circle class="d" cx="5" cy="12" r="1.4" fill="currentColor"/><circle class="d d2" cx="12" cy="12" r="1.4" fill="currentColor"/><circle class="d d3" cx="19" cy="12" r="1.4" fill="currentColor"/>',
 glitch:'<path d="M12 3a9 9 0 0 1 9 9" fill="none" stroke="currentColor"/><path class="g2" d="M21 12a9 9 0 0 1-6 8.5" fill="none" stroke="currentColor"/><path d="M9 20.5A9 9 0 0 1 3 12" fill="none" stroke="currentColor"/><path class="g2" d="M3 12a9 9 0 0 1 5-8" fill="none" stroke="currentColor"/><path d="M12 8v5M12 15.6v.4" stroke="currentColor" stroke-width="1.4"/>',
 stack:'<rect class="b" x="4" y="16" width="16" height="2" fill="currentColor"/><rect class="b b2" x="4" y="11" width="16" height="2" fill="currentColor"/><rect class="b b3" x="4" y="6" width="16" height="2" fill="currentColor"/>',
 synapse:'<g stroke="currentColor" stroke-width=".8" stroke-opacity=".3" fill="none"><path d="M4 8 10 4 18 6 21 13 15 19 7 18 4 8M10 4 12 12 18 6M12 12 21 13M12 12 7 18M4 8 12 12 15 19"/></g><g stroke="currentColor" stroke-width="1.1" fill="none"><path class="syn" d="M4 8 12 12 21 13"/><path class="syn s2" d="M10 4 12 12 15 19"/><path class="syn s3" d="M18 6 12 12 7 18"/></g><g fill="currentColor"><circle class="nd" cx="4" cy="8" r="1.3"/><circle class="nd n2" cx="10" cy="4" r="1.3"/><circle class="nd n3" cx="18" cy="6" r="1.3"/><circle class="nd" cx="21" cy="13" r="1.3"/><circle class="nd n2" cx="15" cy="19" r="1.3"/><circle class="nd n3" cx="7" cy="18" r="1.3"/><circle cx="12" cy="12" r="1.8"/></g>',
 scan:'<path d="M2 12s3.6-6 10-6 10 6 10 6-3.6 6-10 6S2 12 2 12Z" fill="none" stroke="currentColor" stroke-opacity=".6"/><circle cx="12" cy="12" r="2.6" fill="none" stroke="currentColor"/><line class="scanl" x1="3.5" x2="20.5" y1="12" y2="12" stroke="currentColor"/>',
 nodes:'<circle cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" stroke-opacity=".2"/><g class="spin" style="animation-duration:5s"><path d="M12 3 19.8 16.5 4.2 16.5Z" fill="none" stroke="currentColor" stroke-opacity=".5"/><circle cx="12" cy="3" r="1.8" fill="currentColor"/><circle cx="19.8" cy="16.5" r="1.8" fill="currentColor"/><circle cx="4.2" cy="16.5" r="1.8" fill="currentColor"/></g><circle cx="12" cy="12" r="1.4" fill="currentColor"/>',
 hourglass:'<path d="M6 3h12M6 21h12M7 3c0 5 10 5 10 9s-10 4-10 9M17 3c0 5-10 5-10 9s10 4 10 9" fill="none" stroke="currentColor" stroke-opacity=".75"/><rect class="sandt" x="9" y="5" width="6" height="3" fill="currentColor"/><rect class="sandb" x="9" y="16" width="6" height="3" fill="currentColor"/><line class="sandf" x1="12" y1="10" x2="12" y2="15.5" stroke="currentColor" stroke-dasharray="1 2"/>',
 land:'<circle cx="6" cy="5" r="2" fill="none" stroke="currentColor"/><circle cx="6" cy="19" r="2" fill="none" stroke="currentColor"/><circle cx="18" cy="12" r="2.2" fill="currentColor"/><path d="M6 7v10" stroke="currentColor"/><path class="landp" d="M6 8c0 5 9 2 10 4" fill="none" stroke="currentColor" stroke-dasharray="16"/>',
 stop:'<rect x="6" y="6" width="12" height="12" fill="none" stroke="currentColor" stroke-opacity=".8"/><rect x="9" y="9" width="6" height="6" fill="currentColor" fill-opacity=".35"/>',
 check:'<circle cx="12" cy="12" r="9.5" fill="none" stroke="currentColor" stroke-opacity=".4"/><path d="M8 12.5 11 15.5 16.5 9" fill="none" stroke="currentColor" stroke-width="1.3"/>',
};
const g=(k,c='currentColor',s=18)=>`<svg class="ai ${k==='glitch'?'glitch':''}" style="--s:${s}px;color:${c}" viewBox="0 0 24 24" aria-hidden="true">${GL[k]}</svg>`;
const meter=(id,p)=>{$(id).innerHTML=Array.from({length:10},(_,i)=>`<i class="${i<Math.round(p/10)?'on':''}"></i>`).join('')};


const S=SNAP||{loops:[],details:{},builds:{active:[],history:[],runners:[]},at:Date.now()};
const STATEC={'needs-you':'#f05940',crashed:'#f05940',running:'#e59039',waiting:'#d7a658',stopped:'#8a8d93',done:'#76a8ff'};
const ROLEC={coordinator:'#5b9cff',implementer:'#c678dd',reviewer:'#ff7eb6',gate:'#3fb8af',compare:'#4fc1e9',idle:'#d7a658','ready to land':'#76a8ff',stopped:'#8a8d93'};
const BC={running:'#e59039',failed:'#f05940',ok:'#7fd6a2',stopped:'#8a8d93',queued:'#8a8d93'};
const BG={running:'stack',failed:'glitch',ok:'check',stopped:'stop',queued:'drift'};
const roleOf=l=>(l.stage&&l.stage.who)||l.state;
const colorOf=l=>ROLEC[roleOf(l)]||STATEC[l.state]||'#8a8d93';
const glyphOf=l=>({implementer:'orbit',reviewer:'scan',coordinator:'nodes',gate:'sweep',hourglass:'hourglass',land:'land',stop:'stop'})[l.stage&&l.stage.icon]||'drift';
const ago=ms=>{const m=Math.max(0,Math.round((S.at-ms)/60000));return m<60?m+'m':Math.floor(m/60)+'h '+String(m%60).padStart(2,'0')+'m'};
const dur=(a,b)=>{const s=Math.max(0,Math.round((b-a)/1000));return s<60?s+'s':s<3600?Math.round(s/60)+'m':Math.floor(s/3600)+'h '+String(Math.round(s%3600/60)).padStart(2,'0')+'m'};
const scopeOf=l=>{const p=l.scope.split(' ');return p.length>2?p[0]+' +'+(p.length-1):l.scope};
const shortWf=w=>(w||'').replace(/\b([0-9a-f]{7})[0-9a-f]{33}\b/g,'$1');
const shortModel=m=>(m||'').replace('claude-','').replace(/-\d.*$/,'');
const words=n=>['No','One','Two','Three','Four','Five','Six','Seven','Eight'][n]||String(n);
/* the load-time constants of the prototype, recomputed by derive() at start and on each redraw */
let RUN=[],IDLE=[],LAND=[],STOP=[],BALL=[],ORG={},LANES=[],BD=[],BRIEF_HTML='',BRIEF='',NAV=[];
let SEL=0,BSEL=0,STEPSEL=null,ISEL=-1;
/* selection is kept by id so a reorder or a refetch keeps what was picked: loop id, run id, board+"/"+item id */
let SELID=null,BSELID=null,ISELID=null;
const bdId=x=>x?(x.bd||'')+'/'+(x.id!==undefined?x.id:x.r+'#'+x.n):null;
const issueUrl=ref=>{const m=(ref||'').match(/^([\w.-]+)#(\d+)$/);return m?`https://github.com/${ORG[m[1]]||'acme'}/${m[1]}/issues/${m[2]}`:''};
const ghLink=(ref,cls='iss')=>{const u=issueUrl(ref);return u?`<a class="${cls}" href="${u}" target="_blank" rel="noopener" title="Open on GitHub">${esc(ref)} ↗</a>`:`<span class="${cls}">${esc(ref)}</span>`};
const H=(label,n)=>`<div class="h"><span class="lab">${label}</span>${n?`<span class="n">${n}</span>`:''}<span class="e"></span></div>`;

/* ── data: real at 10:05 unless marked sample ── */
const Q={
 decide:[["Ruling: a ‘not a card’ override for drives with a camera folder at the top","mediakit#359","12d",1],["Rule on two left-open steward proposals","pulsecheck#36","16d",1],["Owner check: the TUI layout","rcache#223","5d",1],["Keep or drop worktrees and leftovers","mediakit#451","today",0]],
 check:[["Live proof (c): Get with progress, a Get conflict that asks","rcache#336 · a loop idles on it","today",0],["Views T11: the branch review and the full gate","mediakit#572","today",0],["T6: branch review, gate --full, sitting","mediakit#597","1d",0],["Native windows: task 10, user check","noteapp#236","11d",1]],
 land:[["betaweb · test-perf","1 step · gate green","17h",0],["mediakit · #368","12 steps · Opus review: minors only","7h",0],["shimmer · runner2-gate","1 step · gate green","12h",0],["shimmer · shopping-groups","3 steps · gate green","20h",0]],
};
const STN=[["build","var(--sky)"],["gate","var(--mint)"],["review","var(--orange)"],["land","var(--lime)"]];
const POS=[6,35.3,64.6,94];
const PROPS=[
 {k:"Gate",c:"high · 142 fix rounds",t:"Fix rounds should run the quick gate, not the full one",r:"In <b>38 of 142</b> fix rounds the coordinator ran <b>gate.sh --full</b> (11 min on average) for a change the quick tier covers. Those steps took a median <b>31 min</b> against 19. Nothing in the step prompt says which tier a fix round uses.",eff:[["−12 min","per fix round"],["$40","a week"]],ch:"Step prompt: a fix round runs the quick tier; --full only at a plan's last task.",ev:["rcache 1115 #4","shimmer 1112 #9","betaweb 1105 #22","+35 more"]},
 {k:"Waits on you",c:"medium · 12 waits",t:"Put the linked plan section into the implementer's brief",r:"Seven of twelve betaweb waits asked a question the plan already settles: <b>#412</b> asked which locale file to use, and plan §3 names it.",eff:[["−7","waits a month"],["2 h","of your time"]],ch:"Engine: copy the linked plan section into every implementer brief.",ev:["betaweb #412","betaweb #418","+5 more"]},
 {k:"Review policy",c:"medium · 11 reviews",t:"Narrow noteapp's high-risk list to src/fs and src/sync",r:"Eleven branch reviews cost <b>$96</b>. Nine found minors only; both blocks were in <b>src/fs/</b>, where a bad write loses a file.",eff:[["−$70","a month"]],ch:"noteapp loop.conf: HIGH_RISK = src/fs src/sync.",ev:["noteapp 1104 #12","noteapp 1106 #31","+9 more"]},
];

/* ── renderers ── */
const R={};
R.brief=()=>`<div class="now"><div class="feed world" id="worldf"><canvas id="world" aria-label="3D view of every repo, loop and build; drag to rotate, scroll to zoom"></canvas><div class="fstat" id="fstat"></div><span class="tag">FLEET · LIVE</span><span class="tag2" id="fc">10:19:00</span></div>
<div id="needsw" style="display:contents"><span hidden></span>${H('Needs you',13)}${R.needs(3)}</div></div>`;
R.work=()=>{
 const said=l=>{const f=((S.details[l.id]||{}).feed||[]).filter(x=>x[2]==='say');return f.length?f[f.length-1][3]:''};
 const iss=l=>{const d=(S.details[l.id]||{}).issue;return d?`<a class="iss" href="${esc(d.url)}" target="_blank" rel="noopener">${esc(d.ref)} ↗</a><span class="it">${esc(d.title)}</span>`:`${l.item?ghLink(l.item)+' ':''}<span class="it">${esc(l.title||'')}</span>`};
 const card=l=>`<div class="nl" role="button" tabindex="0" data-loop="${S.loops.indexOf(l)}" style="--c:${colorOf(l)}"><div class="nl1"><span class="lic">${g(glyphOf(l),colorOf(l),24)}</span><b>${esc(l.repo)}</b><span class="sc">${esc(scopeOf(l))}</span><span class="role">${esc(roleOf(l))}</span><span class="tm">step ${l.step} · ${ago(l.since||S.at)}</span></div><div class="nl2">${iss(l)}</div>${said(l)?`<div class="nl3">${esc(said(l))}</div>`:''}</div>`;
 const at=ms=>{const d=new Date(ms),n=new Date(S.at),p=x=>String(x).padStart(2,'0'),hm=`${p(d.getHours())}:${p(d.getMinutes())}`;return d.toDateString()===n.toDateString()?hm:d.toLocaleDateString('en-US',{month:'short',day:'numeric'})+' '+hm};
 const blist=[...(S.builds.active||[]),...(S.builds.history||[]).slice(0,5)];
 const brow=b=>`<div class="nb" role="button" tabindex="0" data-bcard="${BALL.indexOf(b)}"><span class="dotc" style="background:${BC[b.state]||'#8a8d93'};box-shadow:0 0 8px ${BC[b.state]||'#8a8d93'}"></span><span class="nbr"><b>${esc(b.repo)}</b><span class="sc">${esc(b.branch)}</span></span><span class="nbw">${esc(shortWf(b.workflow))}</span><span class="nbt">${at(b.started)}</span><span class="nbd">${b.state==='running'?dur(b.started,S.at):dur(b.started,b.updated)}</span><span class="nbs" style="color:${BC[b.state]||'#ccc'}">${b.state==='ok'?'passed':esc(b.state)}</span></div>`;
 
 const hist=[...LAND,...STOP].slice(0,6);
 const hrow=l=>`<div class="nh" role="button" tabindex="0" data-loop="${S.loops.indexOf(l)}"><span class="lic">${g(glyphOf(l),colorOf(l),18)}</span><span class="nbr"><b>${esc(l.repo)}</b><span class="sc">${esc(scopeOf(l))}</span></span><span class="nht">${esc(l.title||'')}</span><span class="nbs" style="color:${STATEC[l.state]||'#8a8d93'}">${l.state==='done'?'to land':esc(l.state)}</span><span class="nbd">${l.up||''}</span></div>`;
 const head=(cls,title,sub,nums)=>`<div class="sech"><canvas class="${cls}" aria-hidden="true"></canvas><div class="sect"><span class="big">${title}</span><span class="lab">${sub}</span></div><div class="secn">${nums.map(([n,l,c])=>`<span><b style="color:${c}">${n}</b><i>${l}</i></span>`).join('')}</div></div>`;
 return `<div class="now">
${head('hcore','Loops','running · waiting · history',[[RUN.length,'running',ROLEC.implementer],[IDLE.length,'waiting',STATEC.waiting],[LAND.length,'to land',STATEC.done]])}
${RUN.map(card).join('')||'<p class="lnote">No loop is running.</p>'}
${IDLE.length?H('Waiting on you',IDLE.length)+IDLE.map(card).join(''):''}
${H('Ran before',hist.length)}${hist.map(hrow).join('')}
${head('hrig','Builds','running · last 5',[[(S.builds.active||[]).length,'running',BC.running],[BALL.filter(b=>b.state==='failed').length,'red',BC.failed],[BALL.filter(b=>b.state==='ok').length,'passed',BC.ok]])}
<div class="nbh"><span></span><span class="lab">Repo</span><span class="lab">Workflow</span><span class="lab">Started</span><span class="lab">Took</span><span class="lab">Result</span></div>${blist.map(brow).join('')}
</div>`};
R.needs=(cap)=>{
 const grp=(title,items)=>H(title,items.length)+items.slice(0,cap||99).map((q,i)=>`<button class="q" data-q="${title}|${i}"><span class="t">${esc(q[0])}</span><span class="a ${q[3]?'old':''}">${q[2]}</span><span class="s">${esc(q[1])}</span></button>`).join('')+(cap&&items.length>cap?`<button class="qmore" data-qmore="${title}">+${items.length-cap} more</button><div class="qrest" data-qrest="${title}" hidden>${items.slice(cap).map((q,k)=>{const i=k+cap;return `<button class="q" data-q="${title}|${i}"><span class="t">${esc(q[0])}</span><span class="a ${q[3]?'old':''}">${q[2]}</span><span class="s">${esc(q[1])}</span></button>`}).join('')}</div>`:'');
 return alertHTML(false)
 +grp("Decide",Q.decide)+grp("Check it works",Q.check)+grp("Ready to land",Q.land);
};
R.loops=()=>{
 const big=(gl,c,n,lab)=>`<div class="bigst"><span class="bg">${g(gl,c,40)}</span><span class="num" style="color:${c}">${n}</span><span class="lab">${lab}</span></div>`;
 return `<div class="stats">${big('orbit',ROLEC.implementer,RUN.length,'running')}${big('hourglass',STATEC.waiting,IDLE.length,'idle')}${big('land',STATEC.done,LAND.length,'ready to land')}${big('stop',STATEC.stopped,STOP.length,'stopped')}<div class="orn"><canvas id="core" aria-label="Rotating wireframe: one satellite per live loop"></canvas></div></div>`
 +S.loops.map((l,i)=>{const c=colorOf(l),title=l.title||((l.steps[l.steps.length-1]||{}).what)||'';
  return `<div role="button" tabindex="0" class="lrow s-${l.state} ${i===SEL?'sel':''}" data-loop="${i}"><span class="lic">${g(glyphOf(l),c,30)}</span><span class="lw"><b>${esc(l.repo)}</b><span class="sc">${esc(scopeOf(l))}</span><span class="role" style="color:${c}">${esc(roleOf(l))}</span></span><span class="lt"><span class="l1">${l.item?ghLink(l.item)+' ':''}<span class="ti">${esc(title)}</span></span><span class="ph">step ${l.step} · ${esc((l.stage&&l.stage.doing)||'')}</span></span><span class="lag">${ago(l.since)}</span></div>`}).join('');
};
/* film strip: same-size tiles, eight to a page; shared by loop steps and a build's earlier runs */
const stripOff=(sel,n)=>Math.max(0,Math.min(n-8,Math.floor(Math.max(0,sel)/8)*8));
function film(tiles,sel,kind){const page=stripOff(sel,tiles.length);
 return `<div class="fs" data-fk="${kind}" data-sel="${sel}"><button class="arrow l" data-fdir="-1" data-fk="${kind}" aria-label="Earlier" ${sel<=0?'disabled':''}><i></i></button><div class="fwin"><div class="fstrip" data-page="${page}" style="transform:translateX(calc(${-page} * (100% + 6px) / 8))">${tiles.map((t,i)=>`<button class="ftile ${t.cls} ${i===sel?'on':''}" ${t.attr}><span class="n">${t.label}</span><span class="m">${t.meta}</span></button>`).join('')}</div></div><button class="arrow r" data-fdir="1" data-fk="${kind}" aria-label="Later" ${sel>=tiles.length-1?'disabled':''}><i></i></button></div>`}
const endCls=e=>e==='ok'?'e-ok':e==='live'||e==='running'?'e-live':e==='waits'||e==='sidelined'||e==='wait'?'e-wait':e==='stopped'||e==='skip'?'e-stop':'e-fail';
function slideStrip(root,fromSel){const st=root&&root.querySelector('.fstrip');if(!st||fromSel==null||RM||CALM())return;const np=+st.dataset.page,op=stripOff(fromSel,st.children.length);if(np===op)return;
 st.style.transition='none';st.style.transform=`translateX(calc(${-op} * (100% + 6px) / 8))`;st.offsetWidth;st.style.transition='';st.style.transform=`translateX(calc(${-np} * (100% + 6px) / 8))`}
/* steps as a deck: the chosen step large in the middle, its neighbours smaller to the sides, a timeline under it */
const deckPos=off=>{const a=Math.abs(off);return `transform:translateX(calc(-50% + ${off*62}%)) scale(${(1-Math.min(a,3)*.13).toFixed(2)});opacity:${a===0?1:a===1?.5:a===2?.22:0};z-index:${10-Math.min(a,9)};pointer-events:${a>2?'none':'auto'}`};
function stepDeck(l,pick,ST){const N=l.steps.length;if(!N)return '';const fn=pick||l.step,fi=Math.max(0,l.steps.findIndex(x=>x.n===fn)>=0?l.steps.findIndex(x=>x.n===fn):N-1);
 const card=(s,i)=>`<div class="sc2 e-${s.end} ${i===fi?'on':''}" data-sgo="${s.n}" data-si="${i}" style="${deckPos(i-fi)}"><div class="s1"><span class="sn2">${s.end==='ok'?'✓':s.end==='live'?'●':'!'} STEP ${s.n}</span>${s.item?ghLink(s.item,'cl'):''}<span class="sm">${s.mins}m · $${(s.cost||0).toFixed(2)}</span></div><div class="s2">${esc(s.what||'')}</div>${!ST[s.n]&&s.n!==l.step?'<div class="s3">no replay kept</div>':''}</div>`;
 return `<div class="sdk" data-fi="${fi}"><button class="sarr l" data-sdir="-1" aria-label="Earlier step" ${fi===0?'disabled':''}><i></i></button><div class="sdeck">${l.steps.map(card).join('')}</div><button class="sarr r" data-sdir="1" aria-label="Later step" ${fi===N-1?'disabled':''}><i></i></button></div>
 <div class="sline"><span class="sbase"></span><span class="sfill" style="width:${N>1?fi/(N-1)*100:100}%"></span>${l.steps.map((s,i)=>`<button class="sdot e-${s.end} ${i===fi?'on':''}" data-sgo="${s.n}" style="left:${N>1?i/(N-1)*100:50}%" aria-label="Step ${s.n}"></button>`).join('')}<span class="slab l">step ${l.steps[0].n}</span><span class="slab r">step ${l.steps[N-1].n}${l.steps[N-1].n===l.step?' · now':''}</span></div>`}
function goStep(n,fromFi){const l=S.loops[SEL];if(!l)return;STEPSEL=(n==null||n===l.step)?null:n;const e=document.getElementById('w-detail');if(!e)return;
 const wb=e.querySelector('.wb'),sc=wb.scrollTop;rerender('detail');wb.scrollTop=sc;orbScene(e.querySelector('#orb'),colorOf(l));
 slideStrip(e.querySelector('.fs[data-fk="loop"]'),fromFi);const dk=e.querySelector('.sdk');if(dk&&fromFi!=null&&!RM&&!CALM()){const fi=+dk.dataset.fi;const cards=[...dk.querySelectorAll('.sc2')];
  cards.forEach(c=>{c.style.transition='none';c.setAttribute('style',deckPos(+c.dataset.si-fromFi)+';transition:none')});dk.offsetWidth;
  cards.forEach(c=>c.setAttribute('style',deckPos(+c.dataset.si-fi)))}
 const fill=e.querySelector('.sline .sfill');if(fill&&fromFi!=null&&!RM&&!CALM()){const w=fill.style.width;fill.style.transition='none';const N=S.loops[SEL].steps.length;fill.style.width=(N>1?fromFi/(N-1)*100:100)+'%';fill.offsetWidth;fill.style.transition='';fill.style.width=w}
 const h=[...e.querySelectorAll('.h')].find(x=>/Inside|Replay|Live/.test(x.textContent));if(h)h.animate([{opacity:.3},{opacity:1}],{duration:260})}
function stepBy(d){const e=document.getElementById('w-detail'),dk=e&&e.querySelector('.fs[data-fk="loop"]'),l=S.loops[SEL];if(!dk||!l)return;const fi=+dk.dataset.sel,ni=Math.max(0,Math.min(l.steps.length-1,fi+d));if(ni!==fi)goStep(l.steps[ni].n,fi)}
R.detail=()=>{const l=S.loops[SEL];if(!l)return '';const c=colorOf(l),live=S.details[l.id]||{},iss=live.issue,ST=(STEPS||{})[l.id]||{},pick=STEPSEL!=null&&ST[STEPSEL]&&STEPSEL!==l.step?STEPSEL:null,d=pick?ST[pick]:live,ps=pick?l.steps.find(x=>x.n===pick):null;
 return `<div class="dh"><span class="dic"><canvas id="orb" aria-hidden="true"></canvas>${g(glyphOf(l),c,40)}</span><div><div class="dnm"><b>${esc(l.repo)}</b> · ${esc(scopeOf(l))}</div><div class="dm">run ${l.run} · up ${l.up} · step ${l.step} · $${(l.cost||0).toFixed(2)} this run${l.restarts?` · restarted ${l.restarts}×`:''}</div></div><span class="pill" style="background:${STATEC[l.state]||'#8a8d93'};color:#111;margin-left:auto">${esc(l.state==='done'?'ready to land':l.state)}</span></div>
 ${l.note?`<p class="lnote">${esc(l.note)}</p>`:''}
 ${iss?`<div class="issue"><a href="${esc(iss.url)}" target="_blank" rel="noopener">${esc(iss.ref)} ↗</a>${esc(iss.title)} ${iss.plan?`<span class="pill">${esc(iss.plan)}</span>`:''}</div>`:''}
 ${H('Steps',l.steps.length+' this run')}${(()=>{const fn=pick||l.step,fi=Math.max(0,l.steps.findIndex(x=>x.n===fn)>=0?l.steps.findIndex(x=>x.n===fn):l.steps.length-1),s=l.steps[fi]||{};
  return film(l.steps.map(x=>({label:x.n,meta:`${x.mins}m · $${(x.cost||0).toFixed(0)}`,cls:endCls(x.end),attr:`data-sgo="${x.n}"`})),fi,'loop')+(s.n?`<div class="fdet ${endCls(s.end)}"><div class="t1"><span class="mark">${s.end==='ok'?'✓':s.end==='live'?'●':'!'} STEP ${s.n}</span>${s.item?ghLink(s.item,'cl'):''}<span class="meta">${s.mins}m · $${(s.cost||0).toFixed(2)}${!ST[s.n]&&s.n!==l.step?' · no replay kept':''}</span>${pick?'<button class="btn ghost bl" data-step="live">Back to live</button>':''}</div><div class="t2">${esc(s.what||'')}</div></div>`:'')})()}
 ${d.agents&&d.agents.length?H('Inside this step')+d.agents.map(a=>`<div class="ag ${a.under?'under':''}">${g(a.state==='working'?(a.who==='reviewer'?'scan':a.who==='coordinator'?'nodes':'orbit'):'check',ROLEC[a.who]||'#8a8d93',20)}<b style="color:${ROLEC[a.who]||'#ccc'}">${esc(a.who)}</b><span class="mdl">${esc(shortModel(a.model))}</span><span class="dg">${esc(a.doing||'')}</span><span class="st">${a.mins}m · ${a.tools} tools · $${(a.cost||0).toFixed(2)}</span></div>`).join(''):''}
 ${d.feed&&d.feed.length?H(pick?'Replay':'Live',`step ${pick||l.step}${(pick?ps&&ps.item:l.item)?' · '+esc(pick?ps.item:l.item):''}`)+`<div class="feed2">${d.feed.map(f=>`<div><span class="tm">${esc(f[0])}</span><span class="who" style="color:${ROLEC[f[1]]||'#a3b9be'}">${esc(f[1])}</span><span class="tool">${esc(f[2])}</span><span class="tx">${esc(f[3])}</span></div>`).join('')}</div>`:''}`;
};
R.builds=()=>{const cnt=s=>BALL.filter(b=>b.state===s).length;
 return `<div class="runners"><canvas id="rig" aria-label="Rotating wireframe: one cube per runner"></canvas><div class="rlist"><div class="rhd"><span></span><span class="lab">Runner</span><span class="lab">Now</span><span class="lab">Switch</span></div>${(S.builds.runners||[]).map(r=>`<span class="rn2 ${r.busy?'busy':''}">${g(r.busy?'stack':r.online?'drift':'stop',r.busy?BC.running:'#a3b9be',22)}<b>${esc(r.name)}</b><span>${!r.online?'offline':r.busy?'busy':'idle'}</span><span class="pill ${r.switch?'l':''}">${r.switch?'on':'off'}</span></span>`).join('')}</div></div>
 <div class="stats sm">${['running','failed','ok'].map(s=>`<div class="bigst"><span class="bg">${g(BG[s],BC[s],34)}</span><span class="num" style="color:${BC[s]}">${cnt(s)}</span><span class="lab">${s==='ok'?'passed':s}</span></div>`).join('')}</div>`
 +BALL.map((b,i)=>`<div role="button" tabindex="0" class="brow ${i===BSEL?'sel':''}" data-build="${i}"><span class="lic">${g(BG[b.state]||'drift',BC[b.state]||'#8a8d93',26)}</span><span class="lw"><b>${esc(b.repo)}</b><span class="sc">${esc(b.branch)}</span></span><span class="lt"><span class="l1"><a class="iss" href="${esc(b.url)}" target="_blank" rel="noopener" title="Open the run on GitHub">${esc(shortWf(b.workflow))} ↗</a></span><span class="ph">${esc(shortWf(b.title))}</span></span><span class="lag">${dur(b.started,b.updated)}<small>${ago(b.updated)} ago · ${esc(b.runner||'')}</small></span></div>`).join('');
};
const JST=x=>x.status==='in_progress'?'live':x.status==='queued'||x.status==='pending'||x.status==='waiting'?'wait':x.conclusion==='success'?'ok':x.conclusion==='skipped'?'skip':x.conclusion==='cancelled'?'stop':x.conclusion==='failure'||x.conclusion==='timed_out'?'fail':'wait';
const JMARK={ok:'✓',live:'●',wait:'○',skip:'–',stop:'■',fail:'✗'};
const stepSecs=(a,b)=>a&&b?Math.max(0,Math.round((Date.parse(b)-Date.parse(a))/1000)):null;
const fmtS=s=>s==null?'':s<60?s+'s':Math.floor(s/60)+'m '+String(s%60).padStart(2,'0')+'s';
function pipeline(b){const jobs=(JOBS||{})[String(b.id)];if(!jobs||!jobs.length)return '<p class="lnote">No step record for this run.</p>';
 const over=b.state!=='running',fix=x=>{const v=JST(x);return over&&(v==='live'||v==='wait')?(v==='live'?'stop':'skip'):v};
 const all=jobs.flatMap(j=>j.steps.map(st=>({...st,job:j.name,s:fix(st)}))),stopAt=all.find(x=>x.s==='stop'),done=all.filter(x=>x.s==='ok'||x.s==='skip').length,fail=all.find(x=>x.s==='fail'),live=all.find(x=>x.s==='live');
 const at=fail||live||stopAt,idx=at?all.indexOf(at)+1:all.length;
 const head=fail?`<span class="pk fail">Failed at step ${idx} of ${all.length}</span><span class="pt">${esc(fail.name)}</span>`:stopAt?`<span class="pk stop">Stopped at step ${idx} of ${all.length}</span><span class="pt">${esc(stopAt.name)}</span>`:live?`<span class="pk live">Step ${idx} of ${all.length}</span><span class="pt">${esc(live.name)} · ${fmtS(stepSecs(live.started_at,new Date(S.at).toISOString()))}</span>`:`<span class="pk ok">All ${all.length} steps done</span>`;
 return `<div class="psum">${head}<span class="pbar"><i style="width:${all.length?done/all.length*100:0}%"></i>${fail?`<b style="left:${(idx-.5)/all.length*100}%"></b>`:''}</span></div>`+jobs.map(j=>{const js=fix(j);return `<div class="pjob e-${js}"><div class="pjh"><span class="pm">${JMARK[js]}</span><b>${esc(j.name)}</b><span class="meta">${over&&!j.completed_at?'':fmtS(stepSecs(j.started_at,j.completed_at||new Date(S.at).toISOString()))}</span></div><div class="prail">${j.steps.map(st=>{const ss=fix(st);return `<div class="pst e-${ss}"><span class="nd">${JMARK[ss]}</span><span class="pn">${esc(st.name)}</span>${ss==='fail'?'<span class="ptag">failed here</span>':ss==='live'?'<span class="ptag l">running</span>':ss==='stop'?'<span class="ptag s">stopped here</span>':''}<span class="meta">${ss==='wait'||ss==='skip'||(ss==='stop'&&!st.completed_at)?'':fmtS(stepSecs(st.started_at,st.completed_at||new Date(S.at).toISOString()))}</span></div>`}).join('')}</div></div>`}).join('')}
const sameRepo=b=>BALL.map((x,i)=>[x,i]).filter(([x])=>x.repo===b.repo).sort((p,q)=>p[0].started-q[0].started);
function buildBy(d){const b=BALL[BSEL];if(!b)return;const L=sameRepo(b),k=L.findIndex(([,i])=>i===BSEL),n=Math.max(0,Math.min(L.length-1,k+d));if(n!==k)selectBuild(L[n][1],null,k)}
R.bdetail=()=>{const b=BALL[BSEL];if(!b)return '';const c=BC[b.state]||'#8a8d93',live=b.state==='running';
 const L=sameRepo(b),sel=L.findIndex(([,i])=>i===BSEL),hm=ms=>{const d=new Date(ms),p=x=>String(x).padStart(2,'0');return new Date(S.at).toDateString()===d.toDateString()?`${p(d.getHours())}:${p(d.getMinutes())}`:d.toLocaleDateString('en-US',{month:'short',day:'numeric'})};
 return `<div class="dh"><span class="dic">${g(BG[b.state]||'drift',c,40)}</span><div><div class="dnm"><b>${esc(b.repo)}</b> · ${esc(b.branch)}</div><div class="dm">${esc(shortWf(b.workflow))} · ${live?'running '+dur(b.started,S.at):'took '+dur(b.started,b.updated)+' · '+ago(b.updated)+' ago'} · ${esc(b.runner||'')}</div></div><span class="pill" style="background:${c};color:#111;margin-left:auto">${b.state==='ok'?'passed':esc(b.state)}</span></div>
 ${H('Steps',live?'live':'')}${pipeline(b)}
 ${H('Runs on '+esc(b.repo),L.length)}${film(L.map(([x,i])=>({label:hm(x.started),meta:esc(shortWf(x.workflow)).slice(0,22),cls:endCls(x.state==='failed'?'fail':x.state),attr:`data-build="${i}"`})),sel,'build')}
 ${H('Run')}<dl class="kv"><dt>repo</dt><dd>${esc(b.org)}/${esc(b.repo)}</dd><dt>branch</dt><dd>${esc(b.branch)}</dd><dt>trigger</dt><dd>${esc(b.event)}</dd><dt>runner</dt><dd>${esc(b.runner||'—')}</dd><dt>result</dt><dd style="color:${c}">${esc(b.conclusion||b.status)}</dd></dl>
 <div class="acts"><a class="btn solid" href="${esc(b.url)}" target="_blank" rel="noopener" style="text-decoration:none">Open on GitHub</a></div>`;
};

/* ── backlog: the Everything board (#10), snapshot ── */
const BST=["Triage","Ready","In progress","Waiting on you","In review","Backlog","Parked","Done"];
const BSTC={"Triage":"#ee8a4c","Ready":"#e3f1a6","In progress":"#e59039","Waiting on you":"#f05940","In review":"#ff7eb6","Backlog":"#a9c8d0","Parked":"#8a8d93","Done":"#7fd6a2"};
const stOf=x=>x.s==='Backlog'&&!x.l.length&&x.st==='OPEN'?'Triage':x.s;
const bAge=ms=>{const d=Math.max(0,Math.round(((typeof BOARD!=='undefined'?BOARD.at:Date.now())-ms)/864e5));return d<1?'today':d<60?d+'d':Math.round(d/30)+'mo'};
const BF={st:'Triage',repo:'all',q:''};
const bList=()=>BD.map((x,i)=>[x,i]).filter(([x])=>stOf(x)===BF.st&&(BF.repo==='all'||x.r===BF.repo)&&(!BF.q||(x.t+' '+x.r+'#'+x.n).toLowerCase().includes(BF.q))).sort((a,b)=>BF.st==='Triage'?b[0].cr-a[0].cr:b[0].up-a[0].up);
const bCount=st=>BD.filter(x=>stOf(x)===st&&(BF.repo==='all'||x.r===BF.repo)).length;
R.issues=()=>{if(!BD.length)return '<p class="lnote">No board snapshot in this build.</p>';
 const repos=[...new Set(BD.filter(x=>x.st==='OPEN').map(x=>x.r))].sort((a,b)=>BD.filter(x=>x.r===b&&x.st==='OPEN').length-BD.filter(x=>x.r===a&&x.st==='OPEN').length);
 const L=bList();if(ISEL<0||!L.some(([,i])=>i===ISEL))ISEL=L.length?L[0][1]:-1;ISELID=BD[ISEL]?bdId(BD[ISEL]):null;
 return `<div class="bst">${BST.map(st=>`<button class="${st===BF.st?'on':''}" data-bst="${st}" style="--c:${BSTC[st]}"><b>${bCount(st)}</b><span>${st}</span></button>`).join('')}</div>
 <div class="bfil"><input id="bq" placeholder="Search titles" value="${esc(BF.q)}" aria-label="Search issues"><span class="segc">${['all',...repos.slice(0,9)].map(r=>`<button class="${r===BF.repo?'on':''}" data-brepo="${r}">${r}</button>`).join('')}</span></div>
 ${BF.st==='Triage'?`<p class="lnote">New issues nobody has sorted: open, on the Backlog, no label yet. Pick one, then send it to Ready, keep it in the Backlog, park it or close it.</p>`:''}
 <div class="ilist">${L.slice(0,200).map(([x,i])=>`<div role="button" tabindex="0" class="irow ${i===ISEL?'sel':''}" data-iss="${i}"><span class="idot" style="background:${BSTC[stOf(x)]}"></span><span class="ir"><b>${esc(x.r)}</b><span class="mono">#${x.n}</span></span><span class="it">${esc(x.t)}${x.l.slice(0,3).map(l=>`<span class="pill">${esc(l)}</span>`).join('')}</span><span class="ia">${bAge(BF.st==='Triage'?x.cr:x.up)}${x.cm?` · ${x.cm} notes`:""}</span></div>`).join('')||'<p class="lnote">Nothing here.</p>'}${L.length>200?`<p class="lnote">${L.length-200} more; narrow by repo or search.</p>`:''}</div>`};
R.issue=()=>{const x=BD[ISEL];if(!x)return '<p class="lnote">Pick an issue on the left.</p>';const st=stOf(x),c=BSTC[st];
 const body=esc(x.b||'').replace(/^#+ (.*)$/gm,'<b class="bh">$1</b>').replace(/`([^`]+)`/g,'<code>$1</code>');
 return `<div class="dh"><span class="dic">${g(st==='Done'?'check':st==='Waiting on you'?'hourglass':st==='In progress'?'orbit':'drift',c,40)}</span><div><div class="dnm"><b>${esc(x.r)}</b> · #${x.n}</div><div class="dm">opened ${bAge(x.cr)} ago · updated ${bAge(x.up)} ago · ${x.cm} comments</div></div><span class="pill" style="background:${c};color:#111;margin-left:auto">${esc(st)}</span></div>
 <h2 class="ititle">${esc(x.t)}</h2>${x.l.length?`<div class="chips">${x.l.map(l=>`<span class="pill">${esc(l)}</span>`).join('')}</div>`:''}
 ${H(st==='Triage'?'Sort it':'Move it')}<div class="acts imove">${(st==='Triage'?['Ready','Backlog','Parked']:['Ready','In progress','Waiting on you','Backlog','Parked']).filter(m=>m!==st).map((m,j)=>`<button class="btn ${j===0?'solid':''}" data-bmove="${m}">${m==='Ready'?'Send to Ready':m==='Backlog'&&st==='Triage'?'Keep in Backlog':m}</button>`).join('')}<button class="btn ghost" data-bmove="Done">Close</button><a class="btn ghost" href="${esc(x.u)}" target="_blank" rel="noopener" style="text-decoration:none">GitHub ↗</a></div>
 ${H('The issue')}<div class="ibody">${body||'<span class="lnote">No description.</span>'}${(x.b||'').length>=1490?'<p class="lnote">… the rest is on GitHub.</p>':''}</div>`};
R.brain=()=>R.report().replace('</p></div></div>','</p><p class="lab" style="margin-top:8px">Opus · reads events, scores and transcripts · last pass 09:40 · next 13:40</p></div></div>')+`<div class="bcols"><div>${H('Proposals','yours to approve')}
${PROPS.map((p,i)=>`<div class="prop"><div class="k"><span class="pill o">${p.k}</span><span>${p.c}</span></div><h4>${p.t}</h4><p class="why">${p.r}</p><div class="eff">${p.eff.map(e=>`<div><b>${e[0]}</b><span>${e[1]}</span></div>`).join('')}</div><div class="acts"><button class="btn solid" data-act="approve">Approve · file the issue</button><button class="btn ghost" data-pv="${i}">Show the steps</button><button class="btn ghost" data-act="dismiss">Dismiss</button></div></div>`).join('')}
</div><div>${H('Thinking now','reading shimmer steps 1112–1116')}<div class="think" id="think"></div>
${H('Patterns it is watching','7')}
${[["Full gate in fix rounds","38 steps · 4 repos","proposed"],["Questions the plan answers","7 waits · betaweb","proposed"],["Reviews that only find minors","9 of 11 · noteapp","proposed"],["Snapshot tests only in the full tier","5 fix rounds · shimmer","gathering"],["Code written before the test","4 steps · rcache","gathering"],["Usage reset past MAX_HOURS","1 weekend","gathering"]].map(p=>`<div class="pat"><div><div class="t">${p[0]}</div><div class="s">${p[1]}</div></div><span class="pill ${p[2]==='proposed'?'o':''}">${p[2]}</span></div>`).join('')}
${H('What it has learned','carried into every pass')}
<ul class="mem"><li><b>#845 is a known red</b> on runner2 full gates; never blame a branch for it.</li><li><b>noteapp's src/fs</b> is where its reviews catch real bugs.</li><li><b>A quiet weekend</b> is usually the usage limit.</li></ul>
${H('Judges','Haiku vs Opus · 312 steps')}
${[["Tests first",91],["In scope",84],["Gate intact",97],["Done when done",79],["Needless wait",58]].map(([n,p])=>`<div class="jr"><span>${n}</span><span class="jb"><i class="${p<70?'lo':''}" style="width:${p}%"></i><b></b></span><span class="mono" style="color:${p<70?'var(--orange)':'var(--text)'}">${p}%</span></div>`).join('')}
</div></div>`;
R.report=()=>`<div class="grade"><div class="gwrap"><svg viewBox="0 0 110 110" aria-hidden="true"><g class="a"><circle cx="55" cy="55" r="52" fill="none" stroke="#a9c8d0" stroke-opacity=".45" stroke-dasharray="1 4"/></g><g class="b"><path d="M55 10a45 45 0 0 1 45 45" fill="none" stroke="#e3f1a6"/><path d="M55 100a45 45 0 0 1-45-45" fill="none" stroke="#ee8a4c" stroke-opacity=".7"/></g></svg><div class="gl">B+</div></div><div><h3>A fast week with costly reviews</h3><p>Graded on first-try gates, waits on you and spend per task. Up from B.</p></div></div>
<div class="ctr rail"><span class="top"></span><div><span class="lab">Steps</span><div class="num">1,464</div><div class="d" style="color:var(--dim)">29 days</div></div><div><span class="lab">Spend</span><div class="num">$2,429</div><div class="d" style="color:var(--dim)">Nov 2.6× Oct</div></div><div><span class="lab">Per task</span><div class="num">$9.80</div><div class="d up">−14%</div></div><div><span class="lab">First try</span><div class="num">71%</div><div class="d up">+6 pts</div></div><div><span class="lab">Waits</span><div class="num">23</div><div class="d up">−9</div></div><div><span class="lab">Commits</span><div class="num">${DATASETS.commits.total}</div><div class="d" style="color:var(--dim)">6 repos</div></div><div><span class="lab">Problems</span><div class="num">${DATASETS.problems.total}</div><div class="d dn">sample</div></div><div><span class="lab">Opus share</span><div class="num">84%</div><div class="d dn">+3 pts</div></div></div>
<div class="h"><span class="lab">Per day</span><span class="n" id="isoby">${DATASETS[REPM].by} · drag to turn · numbered marks are Brain findings</span><span class="e"></span></div><div class="isow"><div class="mrail" role="tablist" aria-label="What the chart shows">${Object.keys(DATASETS).map(k=>`<button role="tab" aria-selected="${k===REPM}" data-repm="${k}" class="mbtn ${k===REPM?'on':''}"><canvas class="mico" data-ico="${k}" aria-hidden="true"></canvas><span class="mn">${DATASETS[k].name}</span><span class="mt">${DATASETS[k].total}</span></button>`).join('')}</div><div class="iso" id="isof"><canvas id="iso" aria-label="3D per-day field; drag to rotate, scroll to zoom"></canvas>
<div class="isohud tl" id="isotl">${isoTL()}</div>
<div class="isohud tr" id="isotr">${isoTR()}</div>
<div class="isohud bl"><button class="btn ghost" data-iso="iso">Isometric</button><button class="btn ghost" data-iso="top">Top</button><button class="btn ghost" data-iso="side">Side</button></div>
<div class="isotip" id="isotip"></div><span class="hint">drag to rotate · scroll to zoom · hover a column</span></div></div>
${H('From problems to changes','the Brain proposes, you decide, the next steps measure it')}
<div class="lhead"><span></span><div class="ltrack">${LSTAGES.map(s=>`<span class="lab">${s}</span>`).join('')}</div></div>
${LEARN.map(learnRow).join('')}
<p class="lnote">Nothing changes without your review. Approving files an issue on tyson-loop; tyson builds it on a branch; you land it; the Brain compares the next 40 steps with the 40 before and says keep or roll back.</p>`;
const isoTL=()=>{const d=DATASETS[REPM];return `<span class="lab">${d.name} · 29 days${d.real?' · real':''}</span><b>${d.total}</b><span class="mono">${esc(d.sub)}</span>`};
const isoTR=()=>DATASETS[REPM].rows.map(r=>`<span><i style="background:${r[1]}"></i>${esc(r[0])}</span>`).join('');
/* the chart switcher: square buttons, each a small turning wireframe */
const MICOC={spend:'#e3f1a6',commits:'#a8efdf',problems:'#ee8a4c'};
function icoSegs(k){const S=[],B=(x,z,w,h,y0=0)=>{const p=[[x,z],[x+w,z],[x+w,z+w],[x,z+w]];for(let i=0;i<4;i++){const [a,c]=p[i],[d,e]=p[(i+1)%4];S.push([a,y0,c,d,y0,e],[a,y0+h,c,d,y0+h,e],[a,y0,c,a,y0+h,c])}};
 if(k==='commits'){const H=[[.5,1.1,.7],[.9,1.5,.6],[.3,.8,1.2]];for(let i=0;i<3;i++)for(let j=0;j<3;j++)B(-.9+i*.62,-.9+j*.62,.42,H[i][j])}
 else if(k==='spend'){[[-.55,-.3,1.3],[.35,-.45,.9],[-.1,.5,.55]].forEach(([cx,cz,h])=>{const n=12,r=.38,coins=Math.round(h/.13);for(let c=0;c<=coins;c++){const y=c*h/coins;if(c%2&&c!==coins)continue;for(let i=0;i<n;i++){const a=i/n*Math.PI*2,b=(i+1)/n*Math.PI*2;S.push([cx+Math.cos(a)*r,y,cz+Math.sin(a)*r,cx+Math.cos(b)*r,y,cz+Math.sin(b)*r])}}for(let i=0;i<4;i++){const a=i/4*Math.PI*2+.4;S.push([cx+Math.cos(a)*r,0,cz+Math.sin(a)*r,cx+Math.cos(a)*r,h,cz+Math.sin(a)*r])}})}
 else{const t=[0,1.55,0],b=[[-.8,0,-.8],[.8,0,-.8],[.8,0,.8],[-.8,0,.8]];b.forEach((p,i)=>{const q=b[(i+1)%4];S.push([...p,...q],[...p,...t])});S.push([0,.35,0,0,.95,0],[0,.18,0,0,.24,0])}
 return S}
const ICOS={};
function drawIco(cv,dt){const k=cv.dataset.ico,btn=cv.parentElement,on=btn.classList.contains('on'),hov=btn.matches(':hover');const w=cv.clientWidth,h=cv.clientHeight;if(!w)return;const d=Math.min(2,devicePixelRatio||1);if(cv.width!==w*d){cv.width=w*d;cv.height=h*d}
 const c=cv.getContext('2d');c.setTransform(d,0,0,d,0,0);c.clearRect(0,0,w,h);cv._a=(cv._a??.7)+((on||hov)&&!RM&&!CALM()?dt*.7:0);
 const a=cv._a,ca=Math.cos(a),sa=Math.sin(a),s=Math.min(w,h)*.3,cx=w/2,cy=h*.66,P=(x,y,z)=>{const X=x*ca-z*sa,Z=x*sa+z*ca;return [cx+X*s,cy-y*s+Z*s*.45]};
 const col=MICOC[k]||'#a8efdf',segs=ICOS[k]||(ICOS[k]=icoSegs(k));
 /* floor grid */
 c.strokeStyle=on?'rgba(160,196,204,.22)':'rgba(160,196,204,.12)';c.lineWidth=1;c.beginPath();for(let i=-2;i<=2;i++){const f=i*.5;let p=P(f,0,-1.1),q=P(f,0,1.1);c.moveTo(...p);c.lineTo(...q);p=P(-1.1,0,f);q=P(1.1,0,f);c.moveTo(...p);c.lineTo(...q)}c.stroke();
 const path=()=>{c.beginPath();segs.forEach(g=>{c.moveTo(...P(g[0],g[1],g[2]));c.lineTo(...P(g[3],g[4],g[5]))})};
 if(on){c.save();c.globalCompositeOperation='lighter';c.strokeStyle=col+'33';c.lineWidth=4;path();c.stroke();c.restore()}
 c.strokeStyle=on?col:col+(hov?'cc':'70');c.lineWidth=1;path();c.stroke()}
let MICO=0,MICOT=0;
function micons(){if(MICO)return;const step=now=>{const cs=[...document.querySelectorAll('canvas.mico')];if(!cs.length){MICO=0;MICOT=0;return}const dt=MICOT?Math.min(.05,(now-MICOT)/1000):0;MICOT=now;cs.forEach(cv=>drawIco(cv,dt));MICO=requestAnimationFrame(step)};MICO=requestAnimationFrame(step)}
function setRepm(k){REPM=k;const f=document.getElementById('isof');if(!f)return;document.querySelectorAll('[data-repm]').forEach(b=>{b.classList.toggle('on',b.dataset.repm===k);b.setAttribute('aria-selected',b.dataset.repm===k)});
 const old=f.querySelector('canvas'),cv=document.createElement('canvas');disposeIn(old);cv.id='iso';cv.setAttribute('aria-label',old.getAttribute('aria-label'));old.replaceWith(cv);
 $('#isotl').innerHTML=isoTL();$('#isotr').innerHTML=isoTR();$('#isoby').textContent=DATASETS[k].by+' · drag to turn · numbered marks are Brain findings';isoScene(cv,DATASETS[k])}
function learnModal(i){const l=LEARN[i];modal({title:'Learning',ex:LSTAGES[l.at],body:`<h2>${esc(l.t)}</h2><dl class="kv"><dt>measured</dt><dd>${esc(l.m)}</dd><dt>pattern</dt><dd>${esc(l.p)}</dd><dt>the change</dt><dd>${esc(l.c)}</dd><dt>expected</dt><dd>${esc(l.eff)}</dd>${l.res?`<dt>result</dt><dd style="color:${l.res==='kept'?'var(--lime)':'var(--orange)'}">${esc(l.res)}</dd>`:''}</dl>
 ${l.n?`<p>Finding ${l.n} on the Problems view marks where it shows up.</p>`:''}
 <div class="acts">${l.at===3?'<button class="btn solid" data-act="approve">Approve · file the issue</button><button class="btn">Edit the change</button><button class="btn ghost" data-act="dismiss">Reject</button>':l.at<3?'<button class="btn ghost" data-mclose="1">The Brain is still gathering</button>':l.res==='rolled back'?'<button class="btn ghost" data-mclose="1">Rolled back · kept in memory</button>':'<button class="btn ghost" data-mclose="1">Close</button>'}${l.n?`<button class="btn ghost" data-showp="1">Show on Problems</button>`:''}</div>`})}

const LOG0=[["09:48","OPUS","var(--mint)","step started, coordinator"],["09:49","READ","var(--muted)","issue, plan §E11, last 2 reports"],["09:51","GATE","var(--lime)","quick tier passed in 2m 04s"],["09:53","GATE","var(--mint)","full gate sent to runner2 · run 44107108684"],["09:53","WAIT","var(--orange)","on the run, no polling"]];
const LOGQ=[["GATE","var(--mint)","runner2: e2e chat suite 61%"],["GATE","var(--mint)","runner2: visual suite started"],["GATE","var(--red)","#845 twemoji looks: the known red, noted"],["GATE","var(--mint)","runner2: 2,388 of 2,440 tests"],["OPUS","var(--mint)","reading the gate's report"]];
const logLine=l=>`<div><span class="tm">${l[0]}</span><span class="tg" style="color:${l[2]}">${l[1]}</span><span>${l[3]}</span></div>`;
const REP_ROLES=[["Coordinator","#a8efdf"],["Implementer","#88d3f2"],["Reviewer","#ee8a4c"],["Gate","#e3f1a6"]];
const REP_DAYS=[21,52,48,23,43,34,37,31,86,82,107,100,149,66,43,139,201,256,14,0,0,104,152,85,83,126,157,141,48];
const REP_FIND=[[1,17,2,"Reviews on minors-only branches: $96 in 11 reviews"],[2,8,1,"Full gate in fix rounds: 38 steps"],[3,19,0,"Usage limit hit; loops idle all weekend"]];
const repVal=(i,k)=>{const sh=[.3,.27,.35,.08];return Math.round(REP_DAYS[i]*((k==2&&(i==16||i==17))?.5:sh[k]*(1+(((i*7+k*3)%5)-2)*.06)))};
const repDate=i=>{const d=new Date(2026,9,20+i);return d.toLocaleDateString('en-US',{month:'short',day:'numeric'})};
let isoView=null;
/* commits: real, from the local clones (all branches), Oct 20 – Nov 17 */
const COMMITS={"betaweb":[79,175,162,96,97,81,103,92,49,103,67,106,83,78,65,45,49,68,27,2,0,7,78,65,82,82,100,68,74],"mediakit":[53,123,58,135,73,88,32,217,120,83,172,79,89,81,55,74,76,254,3,0,0,0,0,0,0,4,201,207,125],"rcache":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,87,179,211,122,0,0,23,242,101,78,44,42,32,38],"shimmer":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,237,68,0,0,69,65,147,109,43,55,58,4],"noteapp":[0,0,0,0,0,14,0,12,133,105,129,71,100,23,31,103,40,28,1,0,0,0,0,0,0,0,0,0,0],"pulsecheck":[0,0,0,0,0,4,0,0,0,7,20,29,118,74,0,3,0,0,0,2,0,0,0,0,0,0,0,0,0]};
const PRB=[["Gate red","#f05940"],["Fix rounds","#ee8a4c"],["Waits on you","#d7a658"],["Crashes","#ff7eb6"],["Review blocks","#88d3f2"]];
const prbVal=(i,k)=>{const b=[3,6,1.5,.6,.8][k],wave=1+.5*Math.sin(i*.7+k*1.3),spike=(k===1&&i>=15&&i<=18?3.2:1)*(k===2&&(i===19||i===20)?4:1)*(k===0&&(i===17||i===26)?2.6:1);return Math.round(b*wave*spike*(REP_DAYS[i]?1:k===2?1:.1))};
const DATASETS={
 spend:{name:'Spend',by:'by role',rows:REP_ROLES,val:repVal,max:130,ticks:[50,100],fmt:v=>'$'+v,total:'$2,429',sub:'peak $256 · Nov 6',finds:REP_FIND,real:0},
 commits:{name:'Commits',by:'by project · real',rows:Object.keys(COMMITS).map((r,k)=>[r,["#a8efdf","#88d3f2","#c678dd","#e3f1a6","#ee8a4c","#4fc1e9"][k]]),val:(i,k)=>Object.values(COMMITS)[k][i],max:260,ticks:[100,200],fmt:v=>String(v),
  total:Object.values(COMMITS).flat().reduce((a,b)=>a+b,0).toLocaleString('en-US'),sub:'6 repos · all branches',finds:[],real:1},
 problems:{name:'Problems',by:'by kind · sample until measuring lands',rows:PRB,val:prbVal,max:22,ticks:[5,10,15],fmt:v=>String(v),total:'',sub:'',finds:[[1,16,1,"Fix rounds ran the full gate: 38 of 142"],[2,19,2,"Weekend waits: the usage limit, not you"],[3,17,0,"Same twemoji test red on 2 of 4 gates"]],real:0}};
{const P=DATASETS.problems;let tot=0;for(let i=0;i<29;i++)PRB.forEach((_,k)=>tot+=prbVal(i,k));P.total=String(tot);P.sub='gate reds, fix rounds, waits, crashes, blocks'}
let REPM='spend';
/* the learning track: problem → pattern → proposal → your review → built → measured after */
const LEARN=[
 {t:"Fix rounds run the full gate",m:"38 of 142 fix rounds ran gate --full (11 min each)",p:"Gate · 4 repos",c:"Step prompt: a fix round runs the quick tier; --full only at a plan's last task.",at:3,eff:"−12 min a fix round · $40 a week",n:1},
 {t:"Weekend waits are the usage limit",m:"9 waits on Nov 8–9, all past MAX_HOURS",p:"Waits · all loops",c:"Loop: when the 5h limit is near, park the run and say so on the board, not as a wait on you.",at:3,eff:"−9 false waits a month",n:2},
 {t:"A known red blocks landings",m:"#845 failed 2 of 4 full gates on shimmer",p:"Gate red · shimmer",c:"Gate: list known reds per repo; a known red alone does not trip the breaker.",at:2,eff:"fewer held landings",n:3},
 {t:"No polling inside a step",m:"steps idled 17–52 min polling a run",p:"Waits · 3 repos",c:"Step prompt: wait on the run with gh run watch, never a sleep loop.",at:5,eff:"idle in a poll 17–52 min → 0",res:"kept",n:0},
 {t:"Shorter brief template",m:"briefs averaged 2.1k words",p:"Cost · all repos",c:"Brief template cut to the plan section and acceptance bullets.",at:5,eff:"first try 74 → 66%",res:"rolled back",n:0}];
const LSTAGES=["Measured","Pattern","Proposal","Your review","Built","Measured after"];
function learnRow(l,i){return `<div role="button" tabindex="0" class="lrn ${l.at===3?'you':''}" data-learn="${i}"><div class="lt2"><b>${l.n?`<i>${l.n}</i>`:''}${esc(l.t)}</b><span>${esc(l.m)}</span></div><div class="ltrack">${LSTAGES.map((st,k)=>`<span class="ls ${k<l.at?'done':k===l.at?'now':''} ${k===5&&l.res==='rolled back'?'bad':''}">${k===l.at&&k===3?'waiting on you':k===5&&l.res?esc(l.res):k<l.at?'✓':''}</span>`).join('')}</div></div>`}
function isoScene(canvas,ds){
 if(!HAS3||!canvas)return;const wrap=canvas.parentElement,tip=wrap.querySelector('#isotip');
 const r=track(canvas,newRenderer(THREE,canvas));
 const sc=new THREE.Scene(),cam=new THREE.OrthographicCamera(-1,1,1,-1,-100,100);
 const ROWS=ds.rows,N=29,DX=.5,DZ=ROWS.length>4?.8:1.0,X0=-(N-1)*DX/2,Z0=-(ROWS.length-1)*DZ/2,HS=4.2/ds.max;
 const LM=(c,o=1)=>new THREE.LineBasicMaterial({color:c,transparent:true,opacity:o});
 const line=(pts,c,o)=>new THREE.Line(new THREE.BufferGeometry().setFromPoints(pts.map(p=>new THREE.Vector3(...p))),LM(c,o));
 const label=(text,color,size=1)=>{const cv=document.createElement('canvas');cv.width=512;cv.height=64;const x=cv.getContext('2d');x.font='600 30px "Titillium Web"';x.fillStyle=color;x.textAlign='center';x.letterSpacing='5px';x.fillText(text.toUpperCase(),256,42);
  const sp=new THREE.Sprite(new THREE.SpriteMaterial({map:new THREE.CanvasTexture(cv),transparent:true,depthWrite:false}));sp.scale.set(5.6*size,.7*size,1);return sp};
 /* floor: plate, grid, week lines, date and role labels */
 const W=N*DX+.6,D=ROWS.length*DZ+.4,floor=new THREE.Group();sc.add(floor);
 const plate=new THREE.Mesh(new THREE.PlaneGeometry(W,D),new THREE.MeshBasicMaterial({color:0x0f1a1e,transparent:true,opacity:.85}));plate.rotation.x=-Math.PI/2;plate.position.y=-.01;floor.add(plate);
 floor.add(new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(W,.001,D)),LM(0xa9c8d0,.55)));
 for(let i=0;i<N;i++)floor.add(line([[X0+i*DX,0,-D/2],[X0+i*DX,0,D/2]],0xa9c8d0,i%7===0?.35:.08));
 ROWS.forEach((ro,k)=>{floor.add(line([[-W/2,0,Z0+k*DZ],[W/2,0,Z0+k*DZ]],0xa9c8d0,.1));const l=label(ro[0],ro[1],.9);l.position.set(W/2+2.4,.12,Z0+k*DZ);floor.add(l)});
 for(let i=0;i<N;i+=7){const l=label(repDate(i),'#a3b9be',.8);l.position.set(X0+i*DX,.1,D/2+.45);floor.add(l)}
 const lEnd=label(repDate(N-1),'#e3f1a6',.8);lEnd.position.set(X0+(N-1)*DX,.1,D/2+.45);floor.add(lEnd);
 /* height scale: rings at $50 and $100 on a back wall */
 ds.ticks.forEach(v=>{const y=v*HS;floor.add(line([[-W/2,y,-D/2],[W/2,y,-D/2]],0xa9c8d0,.18));const l=label(ds.fmt(v),'#718d95',.7);l.position.set(-W/2-.7,y,-D/2);floor.add(l)});
 /* columns */
 const cols=[],faces=[];
 for(let i=0;i<N;i++)ROWS.forEach((ro,k)=>{const v=ds.val(i,k);if(!v)return;const h=Math.max(.02,v*HS),c=new THREE.Color(ro[1]);
  const g=new THREE.Group();g.position.set(X0+i*DX,0,Z0+k*DZ);
  const geo=new THREE.BoxGeometry(.34,h,.62);geo.translate(0,h/2,0);
  const face=new THREE.Mesh(geo,new THREE.MeshBasicMaterial({color:c,transparent:true,opacity:.16,depthWrite:false}));
  const edge=new THREE.LineSegments(new THREE.EdgesGeometry(geo),LM(c,.9));
  const cap=new THREE.Mesh(new THREE.PlaneGeometry(.34,.62),new THREE.MeshBasicMaterial({color:c,transparent:true,opacity:.55,side:THREE.DoubleSide}));cap.rotation.x=-Math.PI/2;cap.position.y=h;
  g.add(face,edge,cap);g.scale.y=.001;sc.add(g);face.userData={i,k,v};faces.push(face);cols.push({g,edge,face,cap,delay:i*28+k*60,base:.16})});
 /* Brain findings: orange markers floating over their day */
 const marks=ds.finds.map(([n,i,k])=>{const h=ds.val(i,k)*HS,m=new THREE.Group();m.position.set(X0+i*DX,h+.9,Z0+k*DZ);
  const o=new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.OctahedronGeometry(.22)),LM(0xee8a4c,1));m.add(o);
  const l=label(String(n),'#ee8a4c',.7);l.position.y=.5;m.add(l);sc.add(m);
  const drop=line([[0,0,0],[0,-.9,0]],0xee8a4c,.6);m.add(drop);return {m,o,y:h+.9}});
 /* a scan plane sweeps across the days */
 const scan=new THREE.Mesh(new THREE.PlaneGeometry(D,4.6),new THREE.MeshBasicMaterial({color:0xa8efdf,transparent:true,opacity:.05,side:THREE.DoubleSide,depthWrite:false}));scan.rotation.y=Math.PI/2;scan.position.y=2.3;sc.add(scan);
 /* camera: isometric orthographic, drag to turn, wheel to zoom */
 const VIEWS={iso:[.42,.56],top:[0,1.55],side:[0,.04]};
 let az=.42,el=.56,zoom=1,taz=az,tel=el,idleAt=0,drag=null,hover=null;
 isoView=v=>{[taz,tel]=VIEWS[v];idleAt=performance.now()+4000};
 let cw0=0,ch0=0;const fit=()=>{const w=canvas.clientWidth,h=canvas.clientHeight;if(!w||!h)return;if(w!==cw0||h!==ch0){r.setSize(w,h,false);cw0=w;ch0=h}
  const ca=Math.abs(Math.cos(az)),sa=Math.abs(Math.sin(az)),ex=(W+5.5)*ca+(D+1)*sa,ez=(W+4)*sa+(D+1)*ca;
  const hw=ex/2*1.04,hh=(ez*Math.sin(el)+4.4*Math.cos(el))/2*1.02+.2,a=w/h,span=Math.max(hw,hh*a)/zoom;
  cam.left=-span;cam.right=span;cam.top=span/a;cam.bottom=-span/a;cam.updateProjectionMatrix()};
 fit();
 canvas.addEventListener('pointerdown',e=>{drag={x:e.clientX,y:e.clientY};canvas.setPointerCapture(e.pointerId)});
 canvas.addEventListener('pointerup',()=>{drag=null;idleAt=performance.now()});
 canvas.addEventListener('wheel',e=>{e.preventDefault();zoom=Math.max(.6,Math.min(3,zoom*(1-Math.sign(e.deltaY)*.08)));fit();idleAt=performance.now()},{passive:false});
 const ray=new THREE.Raycaster(),mp=new THREE.Vector2();
 canvas.addEventListener('pointermove',e=>{const b=canvas.getBoundingClientRect();
  if(drag){taz-=(e.clientX-drag.x)*.008;tel=Math.max(.04,Math.min(1.55,tel+(e.clientY-drag.y)*.006));az=taz;el=tel;drag={x:e.clientX,y:e.clientY};idleAt=performance.now();tip.style.opacity=0;return}
  mp.set((e.clientX-b.left)/b.width*2-1,-(e.clientY-b.top)/b.height*2+1);ray.setFromCamera(mp,cam);const hit=ray.intersectObjects(faces)[0];
  const f=hit&&hit.object;if(hover&&hover!==f){hover.material.opacity=.16;hover.parent.children[1].material.color.set(ROWS[hover.userData.k][1])}
  hover=f||null;
  if(f){f.material.opacity=.45;f.parent.children[1].material.color.set(0xffffff);const d=f.userData,fd=ds.finds.find(x=>x[1]===d.i&&x[2]===d.k);
   tip.innerHTML=`<span class="lab">${repDate(d.i)} · ${esc(ROWS[d.k][0])}</span><b style="color:${ROWS[d.k][1]}">${ds.fmt(d.v)}</b><span class="mono">day total ${ds.fmt(ROWS.reduce((a,_,k)=>a+ds.val(d.i,k),0))}</span>${fd?`<span class="fd"><i>${fd[0]}</i>${fd[3]}</span>`:''}`;
   tip.style.left=(e.clientX-b.left+14)+'px';tip.style.top=(e.clientY-b.top+14)+'px';tip.style.opacity=1;canvas.style.cursor='crosshair'}
  else{tip.style.opacity=0;canvas.style.cursor='grab'}});
 canvas.addEventListener('pointerleave',()=>{tip.style.opacity=0});
 const t0=performance.now();
 (function loop(){if(!canvas.isConnected)return;const now=performance.now(),t=(now-t0)/1000,ms=now-t0;
  if(!drag&&now-idleAt>4000&&!RM)taz+=.0012;
  az+=(taz-az)*.12;el+=(tel-el)*.12;
  cam.position.set(Math.sin(az)*Math.cos(el)*30,Math.sin(el)*30,Math.cos(az)*Math.cos(el)*30);cam.lookAt(0,2.3*Math.cos(el),0);fit();
  cols.forEach(c=>{const p=RM?1:Math.min(1,Math.max(0,(ms-c.delay)/700));c.g.scale.y=Math.max(.001,1-Math.pow(1-p,3))});
  marks.forEach((k,j)=>{k.o.rotation.y=t*1.4;k.m.position.y=k.y+Math.sin(t*2+j)*.08});
  scan.position.x=X0+((t*3)%(N*DX+2))-1;
  r.render(sc,cam);requestAnimationFrame(loop)})();
}
function chart(){
 const c=[21,52,48,23,43,34,37,31,86,82,107,100,149,66,43,139,201,256,14,0,0,104,152,85,83,126,157,141,48];
 const W=560,Hh=160,L=8,B=16,mx=270,bw=(W-L)/c.length,cols=["#a8efdf","#88d3f2","#ee8a4c","#e3f1a6"],sh=[.3,.27,.35,.08];
 let s='';
 c.forEach((v,i)=>{let y=Hh-B;const x=L+i*bw+2;cols.forEach((col,k)=>{const q=(k==2&&(i==16||i==17))?.5:sh[k]*(1+(((i*7+k*3)%5)-2)*.06);const h=v*q/mx*(Hh-B-16);y-=h;s+=`<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${(bw-4).toFixed(1)}" height="${Math.max(0,h-1).toFixed(1)}" fill="${col}" opacity=".85"/>`});});
 [[1,17,256],[2,8,86],[3,19,22]].forEach(([n,i,v])=>{const x=L+i*bw+bw/2,y=Hh-B-v/mx*(Hh-B-16)-12;s+=`<circle cx="${x}" cy="${y}" r="7.5" fill="#ee8a4c"/><text x="${x}" y="${y+3.5}" text-anchor="middle" font-family="Titillium Web" font-weight="600" font-size="10" fill="#1c0e05">${n}</text>`});
 s+=`<line x1="${L}" x2="${W}" y1="${Hh-B}" y2="${Hh-B}" stroke="rgba(160,196,204,.4)"/><circle cx="${L}" cy="${Hh-B}" r="2.2" fill="#a9c8d0"/><circle cx="${W-2}" cy="${Hh-B}" r="2.2" fill="#a9c8d0"/><text x="${L}" y="${Hh-2}" font-family="JetBrains Mono" font-size="9" fill="#718d95">Oct 20</text><text x="${W}" y="${Hh-2}" text-anchor="end" font-family="JetBrains Mono" font-size="9" fill="#718d95">Nov 17</text>`;
 return `<svg viewBox="0 0 ${W} ${Hh}" width="100%" role="img" aria-label="Spend per day by role, three Brain findings marked">${s}</svg>`;
}
const fmt=s=>`${Math.floor(s/60)}:${String(s%60).padStart(2,'0')}`;
let bp=74;

/* ── three.js: the agent's head (procedural, no real face) ── */
let speaking=false,amp=0;

/* ── three.js: the fleet core ── */
function coreScene(canvas){
 if(!HAS3)return;
 const r=track(canvas,newRenderer(THREE,canvas));
 const sc=new THREE.Scene(),cam=new THREE.PerspectiveCamera(35,1,.1,100);cam.position.set(0,1.1,4.6);cam.lookAt(0,0,0);
 const grp=new THREE.Group();
 grp.add(new THREE.LineSegments(new THREE.WireframeGeometry(new THREE.IcosahedronGeometry(.62,1)),new THREE.LineBasicMaterial({color:0xa8efdf,transparent:true,opacity:.55})));
 grp.add(new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.IcosahedronGeometry(.3,0)),new THREE.LineBasicMaterial({color:0xe3f1a6})));
 const sats=[];
 LANES.forEach((l,i)=>{const rad=1.05+i*.17,tilt=(i-2)*.32;
  const pts=[];for(let j=0;j<=96;j++){const a=j/96*Math.PI*2;pts.push(new THREE.Vector3(Math.cos(a)*rad,0,Math.sin(a)*rad))}
  const ring=new THREE.LineLoop(new THREE.BufferGeometry().setFromPoints(pts),new THREE.LineBasicMaterial({color:0xa9c8d0,transparent:true,opacity:l.dim?.12:.28}));
  const pivot=new THREE.Group();pivot.rotation.x=tilt;pivot.rotation.z=tilt*.5;pivot.add(ring);
  const s=new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.OctahedronGeometry(.09)),new THREE.LineBasicMaterial({color:l.hex}));pivot.add(s);
  grp.add(pivot);sats.push({s,rad,sp:l.dim?0:(l.idle?.08:.35+i*.07),ph:i*1.3})});
 sc.add(grp);
 const fit=()=>{const w=canvas.clientWidth,h=canvas.clientHeight;if(!w||!h)return;r.setSize(w,h,false);cam.aspect=w/h;cam.updateProjectionMatrix()};
 new ResizeObserver(fit).observe(canvas);fit();
 const t0=performance.now();
 (function loop(){if(!canvas.isConnected)return;const t=(performance.now()-t0)/1000;
  grp.rotation.y=t*.18;
  sats.forEach(o=>{const a=o.ph+t*o.sp;o.s.position.set(Math.cos(a)*o.rad,0,Math.sin(a)*o.rad);o.s.rotation.y=t*2});
  r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})();
}
/* ── dot-matrix ticker ── */
function ticker(canvas,text){
 const off=document.createElement('canvas'),oc=off.getContext('2d');const F='600 10px "Titillium Web"';oc.font=F;
 const w=Math.ceil(oc.measureText(text).width)+60;off.width=w;off.height=12;oc.font=F;oc.fillStyle='#fff';oc.textBaseline='top';oc.fillText(text,0,1);
 const data=oc.getImageData(0,0,w,12).data;let pos=0;const ctx=canvas.getContext('2d');
 (function draw(){if(!canvas.isConnected)return;const cw=canvas.clientWidth,chh=canvas.clientHeight||34,P=(chh-2)/12;if(cw&&canvas.width!==cw*2){canvas.width=cw*2;canvas.height=chh*2}
  ctx.setTransform(2,0,0,2,0,0);ctx.clearRect(0,0,cw,chh);
  const cols=Math.floor(cw/P);for(let x=0;x<cols;x++){const sx=(Math.floor(pos)+x)%w;for(let y=0;y<12;y++){const on=data[(y*w+sx)*4+3]>110;ctx.fillStyle=on?'#e3f1a6':'rgba(160,196,204,.07)';ctx.beginPath();ctx.arc(x*P+2,y*P+2,on?P*.36:P*.24,0,6.29);ctx.fill()}}
  pos+=RM?0:.35;requestAnimationFrame(draw)})();
}

/* ── window manager ── */
const APPS={
 loops:{t:"Loops",w:760,h:700,c:`${RUN.length} running`,s:`${IDLE.length} idle · ${LAND.length} to land`,gl:["orbit",ROLEC.implementer]},
 detail:{t:"Loop",w:700,h:700,c:"detail",s:"",gl:["nodes",ROLEC.coordinator]},
 builds:{t:"Builds",w:760,h:460,c:`${(S.builds.active||[]).length} running`,s:`${BALL.filter(b=>b.state==='failed').length} red in history`,gl:["stack",BC.running]},
 bdetail:{t:"Build",w:620,h:560,c:"detail",s:""},
 issues:{t:"Backlog",w:760,h:700,c:"board",s:""},
 issue:{t:"Issue",w:620,h:700,c:"detail",s:""},
 brief:{t:"Now",w:680,h:780,c:"fleet",s:"needs you",gl:["pulse","var(--mint)"]},
 work:{t:"Loops · Builds",w:680,h:780,c:"live",s:"",gl:["orbit","var(--mint)"]},
 needs:{t:"Needs you",w:380,h:700,c:"13",s:"3 older than 5 days",hot:1,gl:["pulse","var(--orange)"]},
 brain:{t:"Brain",w:1000,h:780,c:"3 to approve",s:"thinking about shimmer",gl:["synapse","var(--mint)"]},
 report:{t:"Report",w:1000,h:780,c:"B+",s:"fast week, costly reviews"},
};
const ORDER=["brief","work","needs","loops","detail","builds","bdetail","issues","issue","brain"];
/* everything the prototype computed once at load, from the current data; start() and every redraw call it */
function derive(){
 RUN=S.loops.filter(l=>l.state==='running');IDLE=S.loops.filter(l=>l.state==='waiting');LAND=S.loops.filter(l=>l.state==='done');STOP=S.loops.filter(l=>l.state==='stopped');
 BALL=[...(S.builds.active||[]),...(S.builds.history||[])];
 ORG={};BALL.forEach(b=>{ORG[b.repo]=b.org});Object.values(S.details).forEach(d=>{const m=d.issue&&d.issue.url&&d.issue.url.match(/github\.com\/([^/]+)\/([^/]+)\//);if(m)ORG[m[2]]=m[1]});
 LANES=[...RUN,...IDLE].map(l=>({n:l.repo,s:scopeOf(l),hex:parseInt(colorOf(l).slice(1),16),idle:l.state!=='running'}));
 BD=(typeof BOARD!=='undefined'?BOARD.items:[]);
 BRIEF_HTML=`<b>${words(RUN.length)} loops</b> are running: ${RUN.map(l=>`${l.repo} ${scopeOf(l)}, with the <b>${roleOf(l)}</b> on ${l.item}`).join('; and ')}. ${IDLE.map(l=>`${l.repo} ${scopeOf(l)} is idle, waiting on you for <b>${l.item}</b>. `).join('')}<b>${words(LAND.length)} branches</b> are ready to land. ${(S.builds.active||[]).length?`${S.builds.active[0].runner} is busy with ${S.builds.active[0].repo}'s ${shortWf(S.builds.active[0].workflow)}. `:''}${(()=>{const f=(S.builds.history||[]).find(b=>b.state==='failed');return f?`The last red build was ${f.repo}'s ${shortWf(f.workflow).split(' ')[0]} gate, ${ago(f.updated)} ago.`:''})()}`;
 BRIEF=BRIEF_HTML.replace(/<[^>]+>/g,'');
 /* selection by id: the index follows the id; a vanished id falls back to the prototype's first pick */
 const was=SELID;
 SEL=reselect(S.loops.map(l=>l.id),SELID,Math.max(0,S.loops.findIndex(l=>l.state==='running')));
 SELID=S.loops[SEL]?S.loops[SEL].id:null;if(SELID!==was)STEPSEL=null;
 BSEL=reselect(BALL.map(b=>String(b.id)),BSELID,0);BSELID=BALL[BSEL]?String(BALL[BSEL].id):null;
 ISEL=reselect(BD.map(bdId),ISELID,-1);ISELID=BD[ISEL]?bdId(BD[ISEL]):null;
 APPS.loops.c=`${RUN.length} running`;APPS.loops.s=`${IDLE.length} idle · ${LAND.length} to land`;
 APPS.builds.c=`${(S.builds.active||[]).length} running`;APPS.builds.s=`${BALL.filter(b=>b.state==='failed').length} red in history`;
 NAV=[
 {ws:1,t:"Home",c:"13 need you",s:"loops · builds",gl:["pulse","var(--orange)"],hot:1},
 {ws:2,t:"Loops",c:`${RUN.length} running`,s:`${IDLE.length} idle · ${LAND.length} to land`,gl:["orbit",ROLEC.implementer]},
 {ws:3,t:"Builds",c:`${(S.builds.active||[]).length} running`,s:`${BALL.filter(b=>b.state==='failed').length} red in history`,gl:["stack",BC.running]},
 {ws:4,t:"Backlog",c:`${BD.filter(x=>stOf(x)==="Triage").length} new`,s:`${BD.filter(x=>x.s==='Ready').length} ready · ${BD.filter(x=>x.st==='OPEN').length} open`,gl:["nodes","var(--lime)"],hot:BD.some(x=>stOf(x)==='Triage')},
 {ws:5,t:"Brain",c:"3 to approve",s:"B+ · report · learnings",gl:["synapse","var(--mint)"]}];
}
derive();
const titleOf=k=>k==='detail'&&S.loops[SEL]?S.loops[SEL].repo+' · '+scopeOf(S.loops[SEL]):k==='bdetail'&&BALL[BSEL]?BALL[BSEL].repo+' · '+shortWf(BALL[BSEL].workflow):k==='issue'&&BD[ISEL]?BD[ISEL].r+' #'+BD[ISEL].n:APPS[k].t;
let Z=10,state={},focusK=null;
const desk=$('#desk'),G=12,WSN={1:'Home',2:'Loops',3:'Builds',4:'Backlog',5:'Brain'};
const gut=document.createElement('div');gut.className='gutter';desk.appendChild(gut);
function floatDefaults(){const o={};ORDER.forEach((k,i)=>{o[k]={x:16+i*40,y:16+i*30,w:APPS[k].w,h:Math.min(APPS[k].h,desk.clientHeight-40),open:i<2?1:0}});return o}
const fresh=()=>({mode:'tile',layout:'dwindle',ratio:.5,ws:1,full:null,wss:{1:['brief','work'],2:['loops','detail'],3:['builds','bdetail'],4:['issues','issue'],5:['brain']},apps:floatDefaults()});
try{const s=JSON.parse(localStorage.getItem('tysonos9')||'null');state=(s&&s.apps&&s.wss)?s:fresh()}catch(e){state=fresh()}
const save=()=>{try{localStorage.setItem('tysonos9',JSON.stringify(state))}catch(e){}};
const wsOf=k=>+(Object.keys(state.wss).find(w=>state.wss[w].includes(k))||0);
const visible=()=>state.mode==='tile'?state.wss[state.ws]:ORDER.filter(k=>state.apps[k].open);
function win(k){
 let e=document.getElementById('w-'+k);if(e)return e;
 e=document.createElement('section');e.className='win';e.id='w-'+k;e.setAttribute('aria-label',titleOf(k));e.style.display='none';
 e.style.setProperty('--sd',(-Math.random()*11).toFixed(1)+'s');e.innerHTML=`<span class="sweep"></span><span class="cd a"></span><span class="cd b"></span><span class="cd c"></span><span class="cd d"></span><div class="tb"><span class="nm">${esc(titleOf(k))}</span><span class="pill">${APPS[k].c}</span><svg class="dial" viewBox="0 0 24 24" aria-hidden="true"><g class="r1"><circle cx="12" cy="12" r="10.5" fill="none" stroke="#a9c8d0" stroke-opacity=".5" stroke-dasharray="1 3.1"/></g><g class="r2"><path d="M12 4.5A7.5 7.5 0 0 1 19.5 12" fill="none" stroke="#a8efdf"/><path d="M12 19.5A7.5 7.5 0 0 1 4.5 12" fill="none" stroke="#a8efdf" stroke-opacity=".5"/></g><circle cx="12" cy="12" r="1.6" fill="#e3f1a6"/></svg><span class="ctl"><button data-min="${k}" aria-label="Minimize">–</button><button class="mx" data-max="${k}" aria-label="Fill the screen">□</button><button data-close="${k}" aria-label="Close">×</button></span></div><div class="wb">${R[k]()}</div>`;
 desk.appendChild(e);
 new ResizeObserver(()=>{if(state.mode==='float'&&e.style.display!=='none'&&e.offsetWidth){const a=state.apps[k];a.w=e.offsetWidth;a.h=e.offsetHeight;save()}}).observe(e);
 drag(e,k);e.addEventListener('pointerdown',()=>focus(e));
 if(k==='brief'){worldScene(e.querySelector('#world'))}
 if(k==='work'){gyroScene(e.querySelector('.hcore'));towersScene(e.querySelector('.hrig'))}
 if(k==='loops')gyroScene(e.querySelector('#core'));if(k==='detail')orbScene(e.querySelector('#orb'),colorOf(S.loops[SEL]||{}));if(k==='builds')towersScene(e.querySelector('#rig'));
 if(k==='brain'||k==='report'){isoScene(e.querySelector('#iso'),DATASETS[REPM]);micons()}
 if(k==='brain')type('think',"Two of shimmer's fix rounds share a cause: its snapshot tests only run in the full tier, so the quick gate passes and the full one fails an hour later. That is the fourth repo with this shape; I'll fold it into the <b>gate</b> proposal.");
 return e;
}
function render(){
 document.body.classList.toggle('float',state.mode==='float');desk.classList.toggle('tile',state.mode==='tile');
 const vis=visible();
 ORDER.forEach(k=>{const e=document.getElementById('w-'+k);if(e&&!vis.includes(k))e.style.display='none'});
 if(state.mode==='tile')tile();
 else{gut.style.display='none';vis.forEach(k=>{const a=state.apps[k],e=win(k);Object.assign(e.style,{display:'flex',left:a.x+'px',top:a.y+'px',width:a.w+'px',height:a.h+'px'})})}
 dock();bar();save();flushStale();
}
function rects(n,X,Y,W,Hh){
 const out=[],r=state.ratio;if(n<1)return out;if(n===1)return [{x:X,y:Y,w:W,h:Hh}];
 if(state.layout==='grid'){const c=Math.ceil(Math.sqrt(n)),rows=Math.ceil(n/c);let i=0;for(let ro=0;ro<rows;ro++){const inRow=Math.min(c,n-i),cw=(W-G*(inRow-1))/inRow,rh=(Hh-G*(rows-1))/rows;for(let co=0;co<inRow;co++,i++)out.push({x:X+co*(cw+G),y:Y+ro*(rh+G),w:cw,h:rh})}return out}
 if(state.layout==='master'){const mw=W*r-G/2;out.push({x:X,y:Y,w:mw,h:Hh});const m=n-1,sx=X+mw+G,sw=W-mw-G,cols=m>3?2:1,rows=Math.ceil(m/cols);let i=0;for(let co=0;co<cols;co++){const cw=(sw-G*(cols-1))/cols,inCol=Math.min(rows,m-i),rh=(Hh-G*(inCol-1))/inCol;for(let ro=0;ro<inCol;ro++,i++)out.push({x:sx+co*(cw+G),y:Y+ro*(rh+G),w:cw,h:rh})}return out}
 let a={x:X,y:Y,w:W,h:Hh};
 for(let i=0;i<n;i++){if(i===n-1){out.push(a);break}const q=i===0?r:.6;
  if(i%2===0){const w1=a.w*q-G/2;out.push({x:a.x,y:a.y,w:w1,h:a.h});a={x:a.x+w1+G,y:a.y,w:a.w-w1-G,h:a.h}}
  else{const h1=a.h*q-G/2;out.push({x:a.x,y:a.y,w:a.w,h:h1});a={x:a.x,y:a.y+h1+G,w:a.w,h:a.h-h1-G}}}
 return out;
}
function tile(){
 const list=state.wss[state.ws],W=desk.clientWidth,Hh=desk.clientHeight;
 const show=state.full&&list.includes(state.full)?[state.full]:list;
 list.forEach(k=>{if(!show.includes(k)&&document.getElementById('w-'+k))win(k).style.display='none'});
 const rs=rects(show.length,G,G,W-2*G,Hh-2*G);
 show.forEach((k,i)=>{const e=win(k),r=rs[i];Object.assign(e.style,{display:'flex',left:r.x+'px',top:r.y+'px',width:r.w+'px',height:r.h+'px'})});
 if(show.length>1&&state.layout!=='grid'){Object.assign(gut.style,{display:'block',left:(rs[0].x+rs[0].w)+'px',top:G+'px',height:(Hh-2*G)+'px'})}else gut.style.display='none';
}
function liveBar(){const el=$('#live');if(!el)return;
 const said=l=>{const f=((S.details[l.id]||{}).feed||[]).filter(x=>x[2]==='say');return f.length?f[f.length-1][3]:((l.stage&&l.stage.doing)||'')};
 const lp=RUN.map(l=>{const d=S.details[l.id]||{},ag=(d.agents||[]).filter(a=>a.state==='working'||a.state==='waiting');
  return `<button class="lv" data-loop="${S.loops.indexOf(l)}" style="--c:${colorOf(l)}" title="Open this loop"><span class="l1"><span class="dot"></span><b>${esc(l.repo)}</b>${l.item?`<span class="is">${esc(l.item.replace(/^[\w.-]+#/,'#'))}</span>`:''}<span class="tm">step ${l.step} · ${ago(l.since||S.at)}</span><span class="ags">${ag.map(a=>`<i title="${esc(a.who)} · ${esc(a.state)}" class="${a.state}" style="--r:${ROLEC[a.who]||'#8a8d93'}"></i>`).join('')}</span></span><span class="l2">${esc(said(l))}</span></button>`}).join('');
 const bp=(S.builds.active||[]).map(b=>{const past=(S.builds.history||[]).filter(h=>h.repo===b.repo&&h.workflow===b.workflow&&h.state!=='running'),typ=past.length?past.reduce((a,h)=>a+(h.updated-h.started),0)/past.length:20*60000,el2=S.at-b.started,pc=Math.min(97,Math.round(el2/typ*100));
  return `<button class="lv bd" data-build="${BALL.indexOf(b)}" style="--c:${BC.running}" title="Open this build"><span class="l1"><span class="dot"></span><b>${esc(b.repo)}</b><span class="wh">${esc(shortWf(b.workflow))}</span><span class="tm">${esc(b.runner||'')} · ${dur(b.started,S.at)}</span></span><span class="l2"><span class="pb"><i style="width:${pc}%"></i></span><span class="tm">${pc}% of a usual ${dur(0,typ)}</span></span></button>`}).join('');
 el.innerHTML=`${lp||'<span class="tm">no loop running</span>'}${bp?`<span class="sep"></span>${bp}`:''}`}
function bar(){
 document.querySelectorAll('#mode button').forEach(b=>b.classList.toggle('on',b.dataset.mode===state.mode));
 document.querySelectorAll('#lay button').forEach(b=>b.classList.toggle('on',b.dataset.lay===state.layout));
 const wsb=$('#wsb');if(wsb)wsb.innerHTML=Object.keys(WSN).map(w=>`<button data-ws="${w}" class="${+w===state.ws?'on':''}">${WSN[w]}<i>${w}</i></button>`).join('');
}
function dock(){const keep=document.getElementById('sidehead');
 const on=n=>state.mode==='tile'?state.ws===n:state.wss[n].some(k=>state.apps[k].open);
 const item=a=>{return `<button class="nv ${on(a.ws)?'open':''}" data-ws="${a.ws}"><span class="l"><span class="ix">0${a.ws}</span>${a.t}</span><span class="c">${a.gl?g(a.gl[0],a.gl[1],14):''}${a.c}</span><span class="s ${a.hot?'hot':''}">${a.s}</span></button>`};
 $('#dock').innerHTML=`<div class="nvh"><span class="lab">Tyson</span></div>${NAV.map(item).join('')}<div class="nvfoot"><div class="vctl"><span class="segc" id="mode"><button data-mode="tile">Tile</button><button data-mode="float">Float</button></span><button class="setb" data-act="settings">Settings</button></div></div><button class="agentcard" data-act="chat" aria-label="Talk to tyson"><canvas id="sidehead" aria-hidden="true"></canvas><span class="ac1">TYSON</span><span class="ac2">● online · ask me anything</span></button><div class="uplink"><span>uplink <b>● stable</b></span><span class="bars">${Array.from({length:18},(_,i)=>`<i style="height:${4+((i*7)%7)}px;animation-delay:${(i*.11).toFixed(2)}s"></i>`).join('')}</span><span>runner2 · 1 runner on</span></div>`;
 const nh=document.getElementById('sidehead');if(keep&&nh){nh.replaceWith(keep)}else if(nh)headScene(nh,{small:true});
}
function open(k){const src=lastEl;if(state.mode==='tile'){const w=wsOf(k);if(w&&w!==state.ws){switchWs(w,()=>focus(win(k)));return}if(!w)state.wss[state.ws].push(k);state.full=null}else state.apps[k].open=1;render();const e=win(k);focus(e);if(src)requestAnimationFrame(()=>reveal(e,src,APPS[k].t))}
function close(k){if(state.mode==='tile'){const w=wsOf(k);if(w)state.wss[w]=state.wss[w].filter(x=>x!==k);if(state.full===k)state.full=null}else state.apps[k].open=0;render()}
function focus(e){document.querySelectorAll('.win').forEach(w=>w.classList.remove('focus'));e.classList.add('focus');e.style.zIndex=++Z;focusK=e.id.slice(2)}
function drag(e,k){
 const tb=e.querySelector('.tb');
 tb.addEventListener('pointerdown',ev=>{
  if(ev.target.closest('button'))return;focus(e);tb.setPointerCapture(ev.pointerId);
  const ox=ev.clientX-e.offsetLeft,oy=ev.clientY-e.offsetTop,sx=ev.clientX,sy=ev.clientY;let moving=false,target=null;
  const mv=m=>{
   if(state.mode==='float'){const x=Math.max(-e.offsetWidth+80,Math.min(desk.clientWidth-80,m.clientX-ox)),y=Math.max(0,Math.min(desk.clientHeight-32,m.clientY-oy));e.style.left=x+'px';e.style.top=y+'px';state.apps[k].x=x;state.apps[k].y=y;return}
   if(!moving&&Math.hypot(m.clientX-sx,m.clientY-sy)<5)return;
   if(!moving){moving=true;e.classList.add('dragging');desk.classList.add('live')}
   e.style.left=(m.clientX-ox)+'px';e.style.top=(m.clientY-oy)+'px';
   const hit=document.elementsFromPoint(m.clientX,m.clientY).map(x=>x.closest&&x.closest('.win')).find(w=>w&&w!==e)||null;
   if(hit!==target){target&&target.classList.remove('target');target=hit;target&&target.classList.add('target')}};
  const up=()=>{tb.removeEventListener('pointermove',mv);tb.removeEventListener('pointerup',up);
   if(state.mode==='tile'&&moving){e.classList.remove('dragging');desk.classList.remove('live');
    if(target){target.classList.remove('target');const l=state.wss[state.ws],a=l.indexOf(k),b=l.indexOf(target.id.slice(2));if(a>=0&&b>=0)[l[a],l[b]]=[l[b],l[a]]}
    requestAnimationFrame(tile)}save()};
  tb.addEventListener('pointermove',mv);tb.addEventListener('pointerup',up);
 });
}
gut.addEventListener('pointerdown',ev=>{gut.setPointerCapture(ev.pointerId);desk.classList.add('live');
 const mv=m=>{const L=desk.getBoundingClientRect().left;state.ratio=Math.max(.2,Math.min(.75,(m.clientX-L-G)/(desk.clientWidth-2*G)));tile()};
 const up=()=>{gut.removeEventListener('pointermove',mv);gut.removeEventListener('pointerup',up);desk.classList.remove('live');save()};
 gut.addEventListener('pointermove',mv);gut.addEventListener('pointerup',up)});
function arrange(){if(state.mode==='tile'){state.ratio=.5;state.full=null}else{const d=floatDefaults();ORDER.forEach(k=>{state.apps[k]={...d[k],open:state.apps[k].open}})}render()}
addEventListener('resize',()=>{if(state.mode==='tile')tile()});

/* ── speech: typed, waveform, optional voice ── */
setInterval(()=>{const bars=document.querySelectorAll('#wave i');if(!bars.length)return;amp=speaking?Math.random()*.9+.1:amp*.6;bars.forEach((b,i)=>{const v=speaking?Math.abs(Math.sin(i*.6+Date.now()/90))*Math.random()*30+2:2;b.style.height=v+'px';b.classList.toggle('o',speaking&&v>26)})},90);
function typeInto(id,html,ms,onEnd){const parts=html.split(/(<[^>]+>)/);let out='',pi=0,ci=0;
 const tick=()=>{const s=document.getElementById(id);if(!s){onEnd&&onEnd();return}if(pi>=parts.length){s.innerHTML=out+'<span class="cur"></span>';onEnd&&onEnd();return}
  const p=parts[pi];if(p.startsWith('<')){out+=p;pi++}else{out+=p[ci++]||'';if(ci>=p.length){pi++;ci=0}}
  s.innerHTML=out+'<span class="cur"></span>';setTimeout(tick,RM?0:ms)};setTimeout(tick,RM?0:800)}
function speakText(html,id){speaking=true;typeInto(id,html,28,()=>{speaking=false})}
function type(id,msg){typeInto(id,msg,22)}
function voice(){try{const u=new SpeechSynthesisUtterance(BRIEF);u.rate=1.02;u.pitch=.9;u.onstart=()=>{speaking=true};u.onend=()=>{speaking=false};speechSynthesis.cancel();speechSynthesis.speak(u)}catch(e){toast('Voice','This viewer has no speech; the brief stays as text.',null,1)}}

/* ── modal + toasts ── */
let lastEl=null;
function modal(m){const md=$('#modal');md.innerHTML=`<span class="cd a"></span><span class="cd b"></span><span class="cd c"></span><span class="cd d"></span><div class="tb" style="cursor:default"><span class="nm">${m.title}</span>${m.ex?`<span class="pill">${m.ex}</span>`:''}<span class="ctl"><button data-mclose="1" aria-label="Close">×</button></span></div><div class="mb">${m.body}</div>`;$('#scrim').classList.add('on');md._src=lastEl;
 reveal(md,lastEl,m.title);md.querySelector('[data-mclose]').focus()}
function mclose(){const md=$('#modal');if(!$('#scrim').classList.contains('on'))return;const a=md.getBoundingClientRect(),src=md._src;$('#scrim').classList.remove('on');if(src&&src.isConnected)morph(a,src.getBoundingClientRect(),{dur:360})}
function needModal(group,i){const map={"Decide":Q.decide,"Check it works":Q.check,"Ready to land":Q.land};const q=map[group][i];const land=group==="Ready to land";
 modal({title:group,ex:q[1],body:`<h2>${esc(q[0])}</h2><dl class="kv"><dt>where</dt><dd>${esc(q[1])}</dd><dt>waiting</dt><dd>${q[2]}</dd><dt>blocks</dt><dd>${land?'nothing; the branch is done':'the loop moves past it; its task waits'}</dd></dl><p>${land?'Read the diff, then land it. Tyson never merges on its own.':'Answer on the issue, then resume it. The loop picks it up within 10 seconds.'}</p><div class="acts">${land?'<button class="btn solid">Review the diff</button><button class="btn">Land</button>':'<a class="btn solid" href="https://github.com/" style="text-decoration:none">Open the issue</a><button class="btn">Resume</button>'}<button class="btn ghost" data-mclose="1">Later</button></div>`})}
function propModal(i){const p=PROPS[i];modal({title:"Brain · "+p.k,ex:p.c,body:`<h2>${p.t}</h2><p style="color:var(--text)">${p.r}</p>${H('The steps behind it')}<div style="display:flex;flex-wrap:wrap;gap:6px">${p.ev.map(e=>`<span class="pill">${e}</span>`).join('')}</div>${H('The change')}<p style="color:var(--text)">${p.ch}</p><div class="acts"><button class="btn solid" data-act="approve">Approve · file the issue</button><button class="btn ghost" data-mclose="1">Not now</button></div>`})}
function toast(t,p,acts,ok){const d=document.createElement('div');d.className='toast'+(ok?' ok':'');d.innerHTML=`<button class="x" aria-label="Dismiss">×</button><span class="pill ${ok?'':'r'}">${t}</span><p>${p}</p>${acts?`<div style="display:flex;gap:8px">${acts}</div>`:''}`;$('#toasts').appendChild(d);d.querySelector('.x').onclick=()=>d.remove();if(ok)setTimeout(()=>d.remove(),4000)}
/* film-style alert: the breaker */
function alertHTML(compact){const p=n=>String(n).padStart(2,'0'),d=new Date(S.at);const ts=`${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
 return `<div class="alrt ${compact?'cmp':''}" role="alert"><span class="hz"></span><span class="aswp"></span>
 <div class="ah"><span class="atri"><svg viewBox="0 0 40 40" aria-hidden="true"><g class="ar"><circle cx="20" cy="20" r="18" fill="none" stroke="#ff5a5a" stroke-opacity=".55" stroke-dasharray="2 4"/></g><path d="M20 8 L33 30 L7 30 Z" fill="rgba(255,60,60,.12)" stroke="#ff5a5a" stroke-width="1.6" stroke-linejoin="round"/><path d="M20 15v8" stroke="#ffd2cc" stroke-width="2" stroke-linecap="round"/><circle cx="20" cy="26.5" r="1.3" fill="#ffd2cc"/></svg></span>
 <div class="at"><span class="a1">Alert · breaker tripped</span><span class="a2">Shimmer · landings held</span></div><span class="acode">ERR 845<br>${ts}</span></div>
 <p class="abody">2 of the last 4 full gates failed on the same test, twemoji-looks on sparse fonts. Landings stay held until you resume or #845 lands.</p>
 ${compact?'':`<div class="adata"><span><b>2/4</b><i>full gates red</i></span><span><b>#845</b><i>the same test</i></span><span><b>4</b><i>landings held</i></span></div>`}
 <div class="aacts"><button class="abtn pri" data-act="resume">Resume</button><button class="abtn" data-act="runs">See the runs</button>${compact?'<button class="abtn x" aria-label="Dismiss">Dismiss</button>':''}</div></div>`}
const breakerToast=()=>{const d=document.createElement('div');d.className='toast alrtw';d.innerHTML=alertHTML(true);$('#toasts').appendChild(d);d.querySelector('.abtn.x').onclick=()=>d.remove()};
const breakerToastOld=()=>toast('Breaker','Shimmer landings are held: 2 of the last 4 full gates failed on the same test.','<button class="btn o" data-act="resume">Resume</button><button class="btn ghost" data-act="runs">See the runs</button>');

/* ── events ── */
document.addEventListener('click',e=>{
 if(e.target.closest('a[href]'))return;const t=e.target.closest('button,[data-lane],[data-loop],[data-build],[data-bcard],[data-iss],[data-learn],[data-sgo],#intro');if(!t)return;lastEl=t.closest('.q,.lrow,.brow,.irow,.lrn,.nl,.nb,.nv,.prop,.crit,.fd,.agentcard,.btn,button')||t;
 if(t.id==='intro')return hideIntro();
 if(t.dataset.dk){const k=t.dataset.dk;const el=document.getElementById('w-'+k);(el&&el.style.display!=='none')?focus(el):open(k)}
 else if(t.dataset.home){closeChat();mclose();if(state.mode==='tile')switchWs(1);else{const e=document.getElementById('w-brief');e&&e.style.display!=='none'?focus(e):open('brief')}}
 else if(t.dataset.tile)arrange();
 else if(t.dataset.iso){isoView&&isoView(t.dataset.iso)}
 else if(t.dataset.repm)setRepm(t.dataset.repm);
 else if(t.dataset.act==='settings')settingsModal();
 else if(t.dataset.set){const [k,v]=t.dataset.set.split(':');PREF[k]=v;applyPrefs();settingsModal(true)}
 else if(t.dataset.sdir){stepBy(+t.dataset.sdir)}
 else if(t.dataset.qmore){const r=document.querySelector(`[data-qrest="${t.dataset.qmore}"]`);if(r){r.hidden=!r.hidden;t.textContent=r.hidden?t.textContent.replace('Show fewer','+'+r.children.length+' more'):'Show fewer'}}
 else if(t.dataset.sgo){const dk=document.querySelector('#w-detail .fs[data-fk="loop"]');goStep(+t.dataset.sgo,dk?+dk.dataset.sel:null)}
 else if(t.dataset.fdir){const d=+t.dataset.fdir;if(t.dataset.fk==='loop')stepBy(d);else buildBy(d)}
 else if(t.dataset.step){const v=t.dataset.step,n=v==='live'?null:+v;STEPSEL=STEPSEL===n?null:n;const e=document.getElementById('w-detail');if(e){const sc=e.querySelector('.wb').scrollTop;rerender('detail');orbScene(e.querySelector('#orb'),colorOf(S.loops[SEL]));const wb=e.querySelector('.wb'),ch=e.querySelector('.chip.stp'),row=ch&&ch.parentElement;if(row)row.scrollLeft=ch.offsetLeft-row.offsetLeft-12;const h=[...e.querySelectorAll('.h')].find(x=>/Inside|Replay|Live/.test(x.textContent));if(h)wb.scrollTo({top:wb.scrollTop+h.getBoundingClientRect().top-wb.getBoundingClientRect().top-120,behavior:RM?'auto':'smooth'})}}
 else if(t.dataset.learn!==undefined)learnModal(+t.dataset.learn);
 else if(t.dataset.showp){mclose();setRepm('problems')}
 else if(t.dataset.bst){BF.st=t.dataset.bst;ISEL=-1;ISELID=null;rerender('issues');refreshIssue()}
 else if(t.dataset.brepo){BF.repo=t.dataset.brepo;ISEL=-1;ISELID=null;rerender('issues');refreshIssue()}
 else if(t.dataset.iss!==undefined)selectIssue(+t.dataset.iss,t);
 else if(t.dataset.bmove){const x=BD[ISEL];if(x){const to=t.dataset.bmove;x.s=to;if(to==='Done')x.st='CLOSED';if(to!=='Backlog'&&!x.l.length)x.l=['sorted'];toast('Moved',`${esc(x.r)} #${x.n} → ${to}. On the real board this writes the Status field.`,null,1);ISEL=-1;ISELID=null;rerender('issues');refreshIssue();dock()}}
 else if(t.dataset.mode){state.mode=t.dataset.mode;state.full=null;render()}
 else if(t.dataset.ws){const n=+t.dataset.ws;if(state.mode==='float'){state.wss[n].forEach(k=>state.apps[k].open=1);state.ws=n;render();focus(win(state.wss[n][0]))}else switchWs(n)}
 else if(t.dataset.lay){state.layout=t.dataset.lay;render()}
 else if(t.dataset.max){const k=t.dataset.max;state.full=state.full===k?null:k;tile();save();focus(win(k))}
 else if(t.dataset.close)close(t.dataset.close);
 else if(t.dataset.min)close(t.dataset.min);
 else if(t.dataset.q){const [gr,i]=t.dataset.q.split('|');needModal(gr,+i)}
 else if(t.dataset.pv)propModal(+t.dataset.pv);
 else if(t.dataset.lane){const l=LANES[+t.dataset.lane];if(l.task)open('task');else modal({title:l.n,ex:l.s,body:`<h2>${l.n} · ${l.s}</h2><dl class="kv"><dt>state</dt><dd>${l.lbl||'stopped'}</dd><dt>this run</dt><dd>${l.cost} · ${l.sub}</dd></dl><div class="acts"><button class="btn solid">Attach</button><button class="btn">Stop after this step</button><button class="btn ghost" data-mclose="1">Close</button></div>`})}
 else if(t.dataset.loop!==undefined)selectLoop(+t.dataset.loop,t);
 else if(t.dataset.build!==undefined)selectBuild(+t.dataset.build,t);
 else if(t.dataset.bcard!==undefined){const i=+t.dataset.bcard;BSEL=i;BSELID=BALL[i]?String(BALL[i].id):null;switchWs(3,()=>selectBuild(i))}
 else if(t.dataset.act==='chat')openChat(t);
 else if(t.dataset.act==='closechat')closeChat();
 else if(t.dataset.ask)ask(t.dataset.ask);
 else if(t.dataset.mclose)mclose();
 else if(t.dataset.act==='speak')voice();
 else if(t.dataset.act==='resume'){document.querySelectorAll('.toast').forEach(x=>x.remove());mclose();toast('Breaker reset','Shimmer landings resume. The next full gate runs on runner2.',null,1)}
 else if(t.dataset.act==='approve'){mclose();toast('Issue filed','tyson-loop#51 is on the board, labelled brain. Tyson builds it; the Brain measures it after.',null,1)}
 else if(t.dataset.act==='dismiss')toast('Dismissed','The Brain keeps watching the pattern and brings it back if it grows.',null,1);
 else if(t.dataset.act==='runs')modal({title:"Breaker",ex:"shimmer landings",body:`<h2>2 of the last 4 full gates failed on the same test</h2><p>Both reds name twemoji-looks-sparse-fonts, which #845 tracks. Landings stay held until you resume or #845 lands.</p><div class="acts"><button class="btn o" data-act="resume">Resume anyway</button><button class="btn ghost" data-mclose="1">Keep held</button></div>`});
 else if(t.dataset.act==='replay')showIntro();
 else if(t.id==='bell')breakerToast();
});
$('#scrim').addEventListener('click',e=>{if(e.target.id==='scrim')mclose()});
document.addEventListener('keydown',e=>{
 if(e.key==='Escape'){hideIntro();return mclose()}
 if((e.key==='ArrowLeft'||e.key==='ArrowRight')&&!e.altKey&&!/INPUT|TEXTAREA/.test((e.target.tagName||''))&&!$('#scrim').classList.contains('on')){const d=document.getElementById('w-detail');if(d&&d.style.display!=='none'){e.preventDefault();return stepBy(e.key==='ArrowLeft'?-1:1)}}
 const l=e.target.closest?.('[data-lane],[data-loop],[data-build],[data-bcard],[data-iss],[data-learn]');if(l&&(e.key==='Enter'||e.key===' ')){e.preventDefault();return l.click()}
 if(!e.altKey||state.mode!=='tile')return;
 if(['1','2','3','4','5'].includes(e.key)){e.preventDefault();switchWs(+e.key)}
 else if(e.key.toLowerCase()==='l'){e.preventDefault();const L=['dwindle','master','grid'];state.layout=L[(L.indexOf(state.layout)+1)%3];render()}
 else if(e.key.toLowerCase()==='f'&&focusK&&state.wss[state.ws].includes(focusK)){e.preventDefault();state.full=state.full===focusK?null:focusK;tile();save()}
});
function hideIntro(){const i=$('#intro');if(i&&!i.classList.contains('out')){i.classList.add('out');powerOnAll();setTimeout(breakerToast,1200)}}
/* first load only: each visible pane switches on like a monitor, a bright line across its middle that opens to the full pane */
let poweredOn=false;
function powerOnAll(){if(poweredOn||RM||CALM())return;poweredOn=true;visible().map(k=>document.getElementById('w-'+k)).filter(e=>e&&e.style.display!=='none').forEach((e,i)=>powerOn(e,i*140))}
function powerOn(el,delay){const r=el.getBoundingClientRect();el.style.visibility='hidden';
 const ln=document.createElement('div');Object.assign(ln.style,{position:'fixed',left:r.left+'px',top:(r.top+r.height/2-1)+'px',width:r.width+'px',height:'2px',zIndex:9555,pointerEvents:'none',background:'#e6fbf6',boxShadow:'0 0 18px 3px rgba(var(--mint-rgb),.6)',transform:'scaleX(0)'});document.body.appendChild(ln);
 ln.animate([{transform:'scaleX(0)'},{transform:'scaleX(1)'}],{duration:300,delay,easing:'cubic-bezier(.65,0,.2,1)',fill:'forwards'});
 setTimeout(()=>{el.style.visibility='visible';el.animate([{clipPath:'inset(50% 0 50% 0)',filter:'brightness(1.8)'},{clipPath:'inset(0 0 0 0)',filter:'brightness(1)'}],{duration:420,easing:'cubic-bezier(.2,.8,.2,1)'});
  ln.animate([{opacity:1},{opacity:0}],{duration:380,fill:'forwards'});setTimeout(()=>ln.remove(),400);countUp(el)},delay+300)}
function showIntro(){const i=$('#intro');i.classList.remove('out');setTimeout(hideIntro,2600)}

/* ── live ── */
let secs=10*3600+19*60,li=0;
setInterval(()=>{secs++;const h=Math.floor(secs/3600)%24,m=Math.floor(secs/60)%60,s=secs%60,p=n=>String(n).padStart(2,'0');
 const fc=$('#fc');if(fc)fc.textContent=`${p(h)}:${p(m)}:${p(s)}`;
 
 
 const mg=$('#mgt');if(mg)mg.textContent=fmt(LANES[0].t0);
 if(secs%3===0&&bp<99){bp++;const b=$('#bp');if(b){b.style.width=bp+'%';$('#bpt').textContent=bp+'%'}}
 if(secs%6===0&&li<LOGQ.length){const lg=$('#log');const q=LOGQ[li++];const row=[`${p(h)}:${p(m)}`,...q];LOG0.push(row);if(lg){lg.insertAdjacentHTML('beforeend',logLine(row));lg.scrollTop=lg.scrollHeight}}
},1000);

/* ── boot: wait for the fonts so the ticker draws in Titillium ── */
(document.fonts?document.fonts.ready:Promise.resolve()).then(()=>{
 
 if(state.mode==='tile'){state.ws=1;state.full=null}
 render();booted=true;const first=visible()[0];if(first)focus(win(first));
 let seen=false;try{seen=sessionStorage.getItem('tyson-intro4')==='1';sessionStorage.setItem('tyson-intro4','1')}catch(e){}
 if(seen||RM){$('#intro').classList.add('out');powerOnAll();setTimeout(breakerToast,800)}else setTimeout(hideIntro,2600);
});


/* ── morph: a thin-line frame flies from what you clicked to where the panel lands ── */
function morph(a,b,{dur=480,label=''}={}){
 if(RM||!a||!b||!a.width||!b.width)return;
 /* only the frame and its corner brackets travel from what you clicked to where the pane lands */
 const f=document.createElement('div');f.className='mframe';f.innerHTML='<i></i><i></i><i></i><i></i>'+(label?`<b>${esc(label)}</b>`:'');document.body.appendChild(f);
 const kf=r=>({left:r.left+'px',top:r.top+'px',width:r.width+'px',height:r.height+'px'});
 f.animate([{...kf(a),opacity:.4},{...kf(b),opacity:1}],{duration:dur,easing:'cubic-bezier(.65,0,.2,1)',fill:'forwards'});
 setTimeout(()=>f.animate([{opacity:1},{opacity:0}],{duration:Math.min(280,dur*.6),fill:'forwards'}),dur+60);
 setTimeout(()=>f.remove(),dur+380);
}
function reveal(el,src,label,fast){
 const b=el.getBoundingClientRect();
 if(RM||!src||!src.isConnected){return}
 if(CALM()){el.animate([{opacity:0},{opacity:1}],{duration:160,easing:'ease-out'});return}
 const a=src.getBoundingClientRect(),dur=fast?312:624,open=fast?221:442;
 el.style.visibility='hidden';
 morph(a,b,{dur});
 /* frame and brackets land, then the pane fades in and its blocks cascade into place */
 setTimeout(()=>{el.style.visibility='visible';el.animate([{opacity:0},{opacity:1}],{duration:open*.7,easing:'cubic-bezier(.2,.8,.2,1)'});
  const box=el.querySelector('.wb')||el.querySelector('.mb')||el,blocks=[...box.children].filter(k=>k.getBoundingClientRect().top<innerHeight);
  blocks.slice(0,14).forEach((k,i)=>k.animate([{opacity:0,transform:'translateY(10px)'},{opacity:1,transform:'none'}],{duration:open*1.3,delay:open*.25+i*34,easing:'cubic-bezier(.2,.8,.2,1)',fill:'backwards'}));
  countUp(el)},dur*.85);
}
/* numbers count up when a panel appears */
function countUp(root){
 if(RM)return;
 root.querySelectorAll('.num,.fs .num,.rt b').forEach(n=>{
  const txt=n.textContent,m=txt.match(/^([^0-9]*)([\d,]+(?:\.\d+)?)(.*)$/);if(!m)return;
  const target=parseFloat(m[2].replace(/,/g,'')),dec=(m[2].split('.')[1]||'').length,comma=m[2].includes(',');const t0=performance.now(),d=900;
  (function step(){const k=Math.min(1,(performance.now()-t0)/d),e=1-Math.pow(1-k,3);let v=(target*e).toFixed(dec);if(comma)v=Number(v).toLocaleString('en-US',{minimumFractionDigits:dec,maximumFractionDigits:dec});n.textContent=m[1]+v+m[3];if(k<1)requestAnimationFrame(step)})();
 });
}
/* radar on the desk: slow rotating rings */
desk.insertAdjacentHTML('afterbegin',`<svg class="radar" viewBox="0 0 620 620" aria-hidden="true"><g fill="none" stroke="#a9c8d0"><circle cx="310" cy="310" r="300" stroke-opacity=".5"/><circle cx="310" cy="310" r="220" stroke-opacity=".35"/><circle cx="310" cy="310" r="140" stroke-opacity=".35"/><circle cx="310" cy="310" r="60" stroke-opacity=".5"/></g><g class="a"><circle cx="310" cy="310" r="260" fill="none" stroke="#a9c8d0" stroke-opacity=".6" stroke-dasharray="2 10"/></g><g class="b"><path d="M310 90a220 220 0 0 1 220 220" fill="none" stroke="#a8efdf" stroke-width="1.5"/><circle cx="530" cy="310" r="4" fill="#e3f1a6"/></g><g class="c"><path d="M310 310 310 10A300 300 0 0 1 522 98Z" fill="#a8efdf" fill-opacity=".08"/><line x1="310" y1="310" x2="310" y2="10" stroke="#a8efdf" stroke-opacity=".6"/></g></svg>`);


/* ── the fleet as a 3D world, made honest (fleet-options.html A): every shape is a number ──
   tower = backlog (one slab per 5 open issues) · orbs = working agents · amber diamond = waiting on you
   red pad = last gate failed (pulsing ring = landings held) · blue diamond = ready to land
   middle = every runner; a busy one fills a cube per finished job step and sends packets to its repo */
function fleetModel(){
 const DAY=864e5,R={},get=n=>R[n]||(R[n]={n,left:0,ready:0,you:0,done7:0,loops:[],idle:[],land:0,builds:[]});
 const bAt=(typeof BOARD!=='undefined'&&BOARD.at)||S.at;
 BD.forEach(i=>{const r=get(i.r);if(i.s==='Done'){if(bAt-i.up<7*DAY)r.done7++}else if(i.s!=='Parked'){r.left++;if(i.s==='Ready')r.ready++;if(i.s==='Waiting on you')r.you++}});
 const loops=S.loops.map(l=>{const det=S.details[l.id]||{},ag=(det.agents||[]).filter(a=>a.state==='working'&&a.kind!=='process').map(a=>a.who);
  const L={repo:l.repo,state:l.state,step:l.step,role:roleOf(l),item:l.item||'',agents:ag.length?ag:[roleOf(l)],restarts:l.restarts||0,steps:l.steps||[]},r=get(l.repo);
  if(l.state==='running')r.loops.push(L);else if(l.state==='waiting')r.idle.push(L);else if(l.state==='done')r.land++;return L});
 const builds=BALL.map(b=>({repo:b.repo,state:b.state,runner:b.runner,id:b.id,updated:b.state==='running'?S.at:b.updated}));
 builds.forEach(b=>get(b.repo).builds.push(b));
 const J=JOBS||{};
 const runners=(S.builds.runners||[]).map(x=>{const job=builds.find(b=>b.state==='running'&&b.runner===x.name);let done=0,total=0;
  if(job&&J[job.id])J[job.id].forEach(jb=>jb.steps.forEach(st=>{total++;if(st.status==='completed')done++}));
  return {name:x.name,online:x.online,on:x.switch,err:x.err,job:job?{repo:job.repo,done,total:total||10}:null}});
 const repos=Object.values(R),broke=[];
 repos.forEach(r=>{r.builds.sort((a,b)=>b.updated-a.updated);const fin=r.builds.filter(b=>b.state==='ok'||b.state==='failed');
  r.lastFail=fin[0]&&fin[0].state==='failed'?fin[0]:null;r.held=!!r.lastFail&&fin.slice(0,4).filter(b=>b.state==='failed').length>=2;r.building=r.builds.some(b=>b.state==='running');
  r.act=r.loops.length*1000+(r.building?600:0)+r.idle.length*400+(r.lastFail?200:0)+r.land*100+r.left;
  if(r.lastFail)broke.push(r.n+(r.held?': landings held':': gate red'))});
 loops.forEach(l=>{if(l.state!=='running'&&l.state!=='waiting')return;if(l.steps.slice(-6).some(s=>s.end==='sidelined'))broke.push(l.repo+': step sidelined');if(l.restarts)broke.push(l.repo+': restarted')});
 runners.forEach(x=>{if(!x.online)broke.push(x.name+': offline');else if(x.err)broke.push(x.name+': '+x.err)});
 const list=repos.sort((a,b)=>b.act-a.act),run=loops.filter(l=>l.state==='running');
 return {list,runners,broke,running:run.length,agents:run.reduce((n,l)=>n+l.agents.length,0),busy:runners.filter(x=>x.job).length,left:repos.reduce((n,r)=>n+r.left,0),done7:repos.reduce((n,r)=>n+r.done7,0)};
}
function worldScene(canvas){
 if(!HAS3||!canvas)return;
 const M=fleetModel();SK.set(canvas,fleetKey(M));const hx=h=>parseInt(String(h).replace('var(--orange)','#ee8a4c').slice(1),16),css=c=>'#'+c.toString(16).padStart(6,'0');
 const CC={steel:0xa9c8d0,mint:0xa8efdf,lime:0xe3f1a6,run:0xe59039,wait:0xd7a658,red:0xf05940,blue:0x76a8ff,dim:0x5d7880};
 /* the readout under the world */
 const fs=canvas.parentElement.querySelector('#fstat');
 if(fs){const show=M.list.filter(r=>r.act>0).slice(0,8),rest=M.list.length-show.length;
  const it=(n,l,c,t)=>`<span title="${esc(t||'')}"><b style="${c?'color:'+c:''}">${n}</b><i>${l}</i></span>`;
  fs.innerHTML=it(M.running,'loops running',M.running?BC.running:'',M.agents+' agents working')+it(`${M.busy}/${M.runners.length}`,'runners building',M.busy?BC.running:'')+it(M.left,'issues left','')+it(M.broke.length,'broke',M.broke.length?BC.failed:BC.ok,M.broke.join(' · '))+it(M.done7,'done this week','var(--mint)')+(rest>0?`<em>+${rest} quiet repos</em>`:'')}
 const r=track(canvas,newRenderer(THREE,canvas));
 const sc=new THREE.Scene();sc.fog=new THREE.Fog(0x0b1215,16,34);
 const cam=new THREE.PerspectiveCamera(36,1,.1,100);
 let az=CAMS.az??.5,el=CAMS.el??.74,dist=CAMS.dist??14.5,idleAt=0;
 const place=()=>{cam.position.set(Math.sin(az)*Math.cos(el)*dist,Math.sin(el)*dist,Math.cos(az)*Math.cos(el)*dist);cam.lookAt(0,.4,0)};
 const LM=(c,o=1)=>new THREE.LineBasicMaterial({color:c,transparent:true,opacity:o});
 const circ=(rad,c,o,seg=96)=>{const p=[];for(let i=0;i<=seg;i++){const a=i/seg*Math.PI*2;p.push(new THREE.Vector3(Math.cos(a)*rad,0,Math.sin(a)*rad))}return new THREE.Line(new THREE.BufferGeometry().setFromPoints(p),LM(c,o))};
 const box=(w,h,d,c,o)=>new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(w,h,d)),LM(c,o));
 const label=(lines,color)=>{const cv=document.createElement('canvas');cv.width=512;cv.height=160;const x=cv.getContext('2d');x.textAlign='center';
  x.font='600 40px "Titillium Web"';x.fillStyle=color;x.letterSpacing='8px';x.fillText(lines[0].toUpperCase(),256,46);
  x.letterSpacing='2px';x.font='300 24px "JetBrains Mono"';lines.slice(1).forEach((s,k)=>{x.fillStyle=k===0?'rgba(225,236,238,.92)':'rgba(170,196,202,.8)';x.fillText(String(s).toUpperCase().slice(0,34),256,88+k*32)});
  const sp=new THREE.Sprite(new THREE.SpriteMaterial({map:new THREE.CanvasTexture(cv),transparent:true,depthWrite:false}));sp.scale.set(3.9,1.22,1);return sp};
 /* floor: grid below the pads (no depth fight), outer ring with a fine tick scale */
 const grid=new THREE.GridHelper(26,52,0x2d3f45,0x182226);grid.material.transparent=true;grid.material.opacity=.5;grid.position.y=-.02;sc.add(grid);
 sc.add(circ(6.6,CC.steel,.22));sc.add(circ(2.2,CC.steel,.14));
 const ticks=new THREE.Group();for(let i=0;i<120;i++){const a=i/120*Math.PI*2,l=i%10===0?.4:.15;ticks.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(Math.cos(a)*6.6,0,Math.sin(a)*6.6),new THREE.Vector3(Math.cos(a)*(6.6+l),0,Math.sin(a)*(6.6+l))]),LM(CC.steel,.4)))}sc.add(ticks);
 const live=[],pos={};
 const show=M.list.filter(rp=>rp.act>0).slice(0,8);
 show.forEach((rp,i)=>{const a=i/show.length*Math.PI*2-Math.PI/2,x=Math.cos(a)*4.8,z=Math.sin(a)*4.8;pos[rp.n]=[x,z];
  const g=new THREE.Group();g.position.set(x,0,z);sc.add(g);
  const run=rp.loops.length>0,red=!!rp.lastFail,col=red?CC.red:run?hx(ROLEC[rp.loops[0].role]||'#e59039'):rp.idle.length?CC.wait:CC.steel;
  g.add(box(1.5,.04,1.5,col,run||red?.95:.45));
  const slabs=Math.min(14,Math.ceil(rp.left/5)),H=.16;
  for(let k=0;k<slabs;k++){const top=k===slabs-1,sl=box(.9,.1,.9,top&&run?col:CC.steel,top&&run?.95:.22+.02*k);sl.position.y=.1+k*H;g.add(sl);
   if(top&&run)live.push(t=>{sl.material.opacity=.55+.4*Math.abs(Math.sin(t*2.2))})}
  for(let k=0;k<Math.min(rp.done7,24);k++){const a2=k/24*Math.PI*2;g.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(Math.cos(a2)*.95,.02,Math.sin(a2)*.95),new THREE.Vector3(Math.cos(a2)*1.12,.02,Math.sin(a2)*1.12)]),LM(CC.mint,.9)))}
  const topY=.1+slabs*H;
  rp.loops.forEach((l,li)=>l.agents.forEach((who,k)=>{const c=hx(ROLEC[who]||'#e59039'),orb=new THREE.Group();g.add(orb);
   orb.add(new THREE.LineSegments(new THREE.WireframeGeometry(new THREE.IcosahedronGeometry(.13,1)),LM(c,.95)));const ring=circ(.26,c,.7,40);ring.rotation.x=Math.PI/2;orb.add(ring);
   const ph=k*2.1+li;live.push(t=>{const ang=ph+t*1.3;orb.position.set(Math.cos(ang)*.72,topY+.35+li*.3,Math.sin(ang)*.72);ring.rotation.z=t*1.5})}));
  rp.idle.forEach((l,k)=>{const dm=new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.OctahedronGeometry(.17)),LM(CC.wait,.95));dm.position.set(-.55+k*.3,topY+.35,-.55);g.add(dm)});
  if(rp.land){const dm=new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.OctahedronGeometry(.14)),LM(CC.blue,.95));dm.position.set(.6,.3,-.6);g.add(dm);live.push(t=>{dm.rotation.y=t})}
  if(rp.held){const rr=circ(1.0,CC.red,.8,64);rr.position.y=.03;g.add(rr);live.push(t=>{const u=t*.9%1;rr.scale.setScalar(1+u*.6);rr.material.opacity=.85*(1-u)})}
  const l0=rp.loops[0],l1=run?`${l0.role} · ${l0.item.replace(rp.n,'')} · step ${l0.step}`:rp.idle.length?`waiting on you · ${rp.idle[0].item.replace(rp.n,'')}`:rp.held?'landings held':red?`gate red ${ago(rp.lastFail.updated)} ago`:rp.building?'building':rp.land?`${rp.land} ready to land`:'quiet';
  const lb=label([rp.n,l1,`${rp.left} left · ${rp.done7} done 7d`],css(col));lb.position.set(0,topY+1.45,0);g.add(lb)});
 M.runners.forEach((x,i)=>{const a=i/M.runners.length*Math.PI*2+Math.PI/2,rx=Math.cos(a)*1.25,rz=Math.sin(a)*1.25,g=new THREE.Group();g.position.set(rx,0,rz);sc.add(g);
  const col=!x.online?CC.red:x.job?CC.run:x.on?CC.lime:CC.dim;g.add(box(.8,.04,.8,col,x.online?.9:.5));
  const lb=label([x.name,!x.online?'offline':x.job?`${x.job.repo} · ${x.job.done}/${x.job.total}`:x.on?'idle':'switched off'],css(col));lb.scale.set(2.9,.92,1);lb.position.set(0,x.job?2.4:.95,0);g.add(lb);
  if(x.job){const tot=Math.min(16,x.job.total),done=Math.round(x.job.done/x.job.total*tot);
   for(let k=0;k<tot;k++){const cb=box(.3,.09,.3,CC.mint,k<done?.9:.12);cb.position.y=.1+k*.11;g.add(cb);if(k===done)live.push(t=>{cb.material.opacity=.3+.5*Math.abs(Math.sin(t*4))})}
   const to=pos[x.job.repo];if(to){sc.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints([new THREE.Vector3(rx,.03,rz),new THREE.Vector3(to[0]*.82,.03,to[1]*.82)]),LM(col,.45)));
    for(let q=0;q<3;q++){const m=new THREE.Mesh(new THREE.BoxGeometry(.08,.08,.08),new THREE.MeshBasicMaterial({color:CC.lime}));sc.add(m);live.push(t=>{const u=(t*.4+q/3)%1;m.position.set(to[0]*.82+(rx-to[0]*.82)*u,.08,to[1]*.82+(rz-to[1]*.82)*u)})}}}});
 /* controls: drag rotates, wheel zooms; it turns slowly on its own only while something runs */
 const anyLive=M.running>0||M.busy>0;let drag=null;
 canvas.addEventListener('pointerdown',e=>{drag={x:e.clientX,y:e.clientY};canvas.setPointerCapture(e.pointerId);e.stopPropagation()});
 canvas.addEventListener('pointermove',e=>{if(!drag)return;az-=(e.clientX-drag.x)*.008;el=Math.max(.12,Math.min(1.35,el+(e.clientY-drag.y)*.006));drag={x:e.clientX,y:e.clientY};idleAt=performance.now()});
 canvas.addEventListener('pointerup',()=>{drag=null;idleAt=performance.now()});
 canvas.addEventListener('wheel',e=>{e.preventDefault();dist=Math.max(7,Math.min(24,dist*(1+Math.sign(e.deltaY)*.08)));idleAt=performance.now()},{passive:false});
 const fit=()=>{const w=canvas.clientWidth,h=canvas.clientHeight;if(!w||!h)return;r.setSize(w,h,false);cam.aspect=w/h;cam.updateProjectionMatrix()};
 new ResizeObserver(fit).observe(canvas);fit();
 const t0=performance.now();
 (function loop(){if(!canvas.isConnected){r.dispose();return}const now=performance.now(),t=(now-t0)/1000;
  if(anyLive&&!drag&&now-idleAt>3500&&!CALM())az+=.0012;
  CAMS.az=az;CAMS.el=el;CAMS.dist=dist;place();live.forEach(f=>f(t));r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})();
}


/* ── page transition: panels fold, a sweep crosses, the page name flashes, new panels open in turn ── */
let switching=false;
function switchWs(n,after){
 if(n===state.ws||switching){after&&after();return}
 if(RM||state.mode!=='tile'||CALM()){state.ws=n;state.full=null;render();if(CALM()&&!RM)visible().forEach(k=>{const e=document.getElementById('w-'+k);e&&e.animate([{opacity:0},{opacity:1}],{duration:180,easing:'ease-out'})});after&&after();return}
 switching=true;
 const outs=visible().map(k=>document.getElementById('w-'+k)).filter(Boolean);
 outs.forEach((e,i)=>e.animate([{clipPath:'inset(0 0 0 0)',opacity:1},{clipPath:'inset(50% 0 50% 0)',opacity:.2}],{duration:390,delay:i*52,easing:'cubic-bezier(.65,0,.35,1)',fill:'forwards'}));
 const ov=document.createElement('div');ov.className='wsx';
 ov.innerHTML=`<span class="sw"></span><span class="ln"></span>`;
 desk.appendChild(ov);
 setTimeout(()=>{
  outs.forEach(e=>e.getAnimations().forEach(a=>a.cancel()));
  state.ws=n;state.full=null;render();
  visible().forEach((k,i)=>{const e=win(k);e.animate([{clipPath:'inset(50% 0 50% 0)',opacity:0,transform:'translateY(8px)'},{clipPath:'inset(0 0 0 0)',opacity:1,transform:'none'}],{duration:600,delay:234+i*143,easing:'cubic-bezier(.2,.8,.2,1)',fill:'backwards'});setTimeout(()=>countUp(e),260+i*143)});
  setTimeout(()=>{ov.remove();switching=false;after&&after()},1040);
 },416);
}


/* ── Home interactions ── */
/* ── live: redraw from fresh data ── */
let booted=false;
const lanesKey=()=>JSON.stringify([RUN.map(colorOf),IDLE.length]);
const runnersKey=()=>JSON.stringify([(S.builds.runners||[]).map(r=>[r.name,!!r.busy]),(S.builds.active||[]).map(b=>[b.id,b.runner,b.started]),(S.builds.history||[]).length]);
/* what the world draws: the counts, labels and shapes of fleetModel, not its raw rows; the ago() text moves each minute */
const fleetKey=M=>JSON.stringify(M,(k,v)=>k==='steps'&&Array.isArray(v)?v.length+':'+v.slice(-6).map(x=>x.end).join():v)+M.list.map(r=>r.lastFail?ago(r.lastFail.updated):'').join();
/* the 3D scenes of each pane: [selector, input key now, build] */
const SC={
 work:[['.hcore',lanesKey,gyroScene],['.hrig',runnersKey,towersScene]],
 loops:[['#core',lanesKey,gyroScene]],
 builds:[['#rig',runnersKey,towersScene]],
 detail:[['#orb',()=>colorOf(S.loops[SEL]||{}),c=>orbScene(c,colorOf(S.loops[SEL]||{}))]]};
const ALLK=['loops','builds','steps','jobs','board','needs'];
const PANE_KINDS={brief:ALLK,work:['loops','builds'],needs:['needs'],loops:['loops','builds'],detail:['loops','steps'],builds:['builds'],bdetail:['builds','jobs'],issues:['board'],issue:['board']};
const STALE=new Set(); /* panes that changed while hidden: refreshed when shown */
let wantedL=null,wantedB=null,navKey='';
function wantSel(){if(!live)return;const l=S.loops[SEL],b=BALL[BSEL];
 if(l){if(l.id!==wantedL){wantedL=l.id;live.wantDetail(l.id)}live.wantStep(l.id)}
 if(b&&String(b.id)!==wantedB){wantedB=String(b.id);live.wantJobs(b.id)}
 (S.builds.active||[]).forEach(x=>live.wantJobs(x.id))}
/* a .wb pane: new markup, same scroll, and a 3D scene only where its input key changed */
function refresh(k,e){
 const specs=SC[k]||[],sc=e.querySelector('.wb').scrollTop,wb0=e.querySelector('.wb');
 const keep=specs.map(([sel,key])=>{const c=wb0.querySelector(sel);if(c&&SK.get(c)===key()){c.remove();return c}return null});
 rerender(k);const wb=e.querySelector('.wb');
 specs.forEach(([sel,,build],i)=>{const n=wb.querySelector(sel);if(!n)return;if(keep[i])n.replaceWith(keep[i]);else build(n)});
 wb.scrollTop=sc}
/* Home: the needs part redraws alone (the hidden span keeps .h:first-child from zeroing the header's margin); the world only when what it draws changed (its camera is kept) */
function refreshBrief(e){
 const wb=e.querySelector('.wb'),sc=wb.scrollTop,nw=wb.querySelector('#needsw');
 if(nw){disposeIn(nw);nw.innerHTML=`<span hidden></span>${H('Needs you',13)}${R.needs(3)}`}
 const cv=wb.querySelector('#world');
 if(cv&&SK.get(cv)!==fleetKey(fleetModel())){disposeIn(cv);const n=cv.cloneNode(false);cv.replaceWith(n);worldScene(n)}
 wb.scrollTop=sc}
function paneRefresh(k,e){if(k==='brief')refreshBrief(e);else refresh(k,e)}
function flushStale(){STALE.forEach(k=>{const e=document.getElementById('w-'+k);if(e&&e.style.display!=='none'){STALE.delete(k);paneRefresh(k,e)}})}
function redraw(kinds){
 S.at=Date.now();derive();
 if(!booted)return;
 const ks=kinds?[...kinds]:ALLK;
 wantSel();
 ORDER.forEach(k=>{const e=document.getElementById('w-'+k);if(!e)return;
  if(k in APPS&&(k==='loops'||k==='builds')){const p=e.querySelector('.tb .pill');if(p)p.textContent=APPS[k].c}
  if(k==='detail'||k==='bdetail'||k==='issue')retitle(e,k);
  if(!(PANE_KINDS[k]||[]).some(x=>ks.includes(x)))return;
  if(e.style.display==='none')STALE.add(k);else paneRefresh(k,e)});
 const nk=JSON.stringify(NAV);if(nk!==navKey){navKey=nk;dock()}}
if(live)setInterval(()=>redraw(null),60000);
function rerender(k){const e=document.getElementById('w-'+k);if(!e)return null;const wb=e.querySelector('.wb');disposeIn(wb);wb.innerHTML=R[k]();return e}
function retitle(e,k){e.querySelector('.tb .nm').textContent=titleOf(k);e.setAttribute('aria-label',titleOf(k))}
function selectLoop(i,src){
 if(i!==SEL)STEPSEL=null;SEL=i;SELID=S.loops[i]?S.loops[i].id:null;wantSel();document.querySelectorAll('.lrow').forEach(r=>r.classList.toggle('sel',+r.dataset.loop===i));
 const e=document.getElementById('w-detail');
 if(e){rerender('detail');retitle(e,'detail');orbScene(e.querySelector('#orb'),colorOf(S.loops[SEL]))}
 if(!e||e.style.display==='none'){open('detail');return}
 if(src)reveal(e,src,titleOf('detail'),1);
}
function refreshIssue(){const e=document.getElementById('w-issue');if(e){rerender('issue');retitle(e,'issue')}}
function selectIssue(i,src){
 ISEL=i;ISELID=bdId(BD[i]);document.querySelectorAll('.irow').forEach(r=>r.classList.toggle('sel',+r.dataset.iss===i));
 const e=document.getElementById('w-issue');refreshIssue();
 if(!e||e.style.display==='none'){open('issue');return}
 if(src)reveal(e,src,titleOf('issue'),1);
}
document.addEventListener('input',e=>{if(e.target.id==='bq'){BF.q=e.target.value.toLowerCase();ISEL=-1;ISELID=null;const w=document.getElementById('w-issues');if(!w)return;const L=bList();w.querySelector('.ilist').outerHTML=new DOMParser().parseFromString(R.issues(),'text/html').querySelector('.ilist').outerHTML;refreshIssue()}});
function selectBuild(i,src,fromSel){
 BSEL=i;BSELID=BALL[i]?String(BALL[i].id):null;wantSel();document.querySelectorAll('.brow').forEach(r=>r.classList.toggle('sel',+r.dataset.build===i));
 const e=document.getElementById('w-bdetail');
 if(e){rerender('bdetail');retitle(e,'bdetail');slideStrip(e.querySelector('.fs[data-fk="build"]'),fromSel)}
 if(!e||e.style.display==='none'){open('bdetail');return}
 if(src)reveal(e,src,titleOf('bdetail'),1);
}
function buildModal(i){const b=BALL[i];if(!b)return;
 modal({title:'Build · '+esc(b.repo),ex:b.state==='ok'?'passed':b.state,body:`<h2>${esc(shortWf(b.title))}</h2>
 <dl class="kv"><dt>repo</dt><dd>${esc(b.org)}/${esc(b.repo)}</dd><dt>branch</dt><dd>${esc(b.branch)}</dd><dt>workflow</dt><dd>${esc(shortWf(b.workflow))}</dd><dt>trigger</dt><dd>${esc(b.event)}</dd><dt>runner</dt><dd>${esc(b.runner||'—')}</dd><dt>took</dt><dd>${dur(b.started,b.updated)} · finished ${ago(b.updated)} ago</dd><dt>result</dt><dd style="color:${BC[b.state]||'#ccc'}">${esc(b.conclusion||b.status)}</dd></dl>
 <div class="acts"><a class="btn solid" href="${esc(b.url)}" target="_blank" rel="noopener" style="text-decoration:none">Open on GitHub</a><button class="btn ghost" data-mclose="1">Close</button></div>`})}

/* ── 3D ornaments ── */
function miniRenderer(canvas,camZ){const r=track(canvas,newRenderer(THREE,canvas));const sc=new THREE.Scene(),cam=new THREE.PerspectiveCamera(35,1,.1,50);cam.position.set(0,.6,camZ);cam.lookAt(0,0,0);
 const fit=()=>{const w=canvas.clientWidth,h=canvas.clientHeight;if(!w||!h)return;r.setSize(w,h,false);cam.aspect=w/h;cam.updateProjectionMatrix()};new ResizeObserver(fit).observe(canvas);fit();return {r,sc,cam}}
function orbScene(canvas,css){if(!HAS3||!canvas)return;SK.set(canvas,css);const {r,sc,cam}=miniRenderer(canvas,3.2);const c=parseInt((css||'#a8efdf').slice(1),16);
 const g1=new THREE.LineSegments(new THREE.WireframeGeometry(new THREE.IcosahedronGeometry(.55,1)),new THREE.LineBasicMaterial({color:c,transparent:true,opacity:.75}));sc.add(g1);
 const ring=(rad,o)=>{const p=[];for(let i=0;i<=64;i++){const a=i/64*Math.PI*2;p.push(new THREE.Vector3(Math.cos(a)*rad,0,Math.sin(a)*rad))}return new THREE.Line(new THREE.BufferGeometry().setFromPoints(p),new THREE.LineBasicMaterial({color:c,transparent:true,opacity:o}))};
 const r1=ring(.9,.7),r2=ring(1.05,.35);r2.rotation.x=1.1;sc.add(r1,r2);const t0=performance.now();
 (function loop(){if(!canvas.isConnected)return;const t=(performance.now()-t0)/1000;g1.rotation.y=t*.7;g1.rotation.x=t*.3;r1.rotation.x=Math.sin(t*.5)*.6;r2.rotation.y=t*.9;r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})()}
function rigScene(canvas){if(!HAS3||!canvas)return;const {r,sc,cam}=miniRenderer(canvas,4.4);const rs=S.builds.runners||[];const items=[];
 rs.forEach((ru,i)=>{const x=(i-(rs.length-1)/2)*1.25;const c=ru.busy?0xe59039:ru.switch?0xa8efdf:0x5d7880;
  const cube=new THREE.LineSegments(new THREE.EdgesGeometry(new THREE.BoxGeometry(.6,.6,.6)),new THREE.LineBasicMaterial({color:c,transparent:true,opacity:ru.online?.95:.3}));cube.position.x=x;sc.add(cube);
  const p=[];for(let k=0;k<=48;k++){const a=k/48*Math.PI*2;p.push(new THREE.Vector3(Math.cos(a)*.55,0,Math.sin(a)*.55))}
  const ring=new THREE.Line(new THREE.BufferGeometry().setFromPoints(p),new THREE.LineBasicMaterial({color:c,transparent:true,opacity:ru.busy?.8:.25}));ring.position.x=x;sc.add(ring);items.push({cube,ring,busy:ru.busy})});
 const t0=performance.now();(function loop(){if(!canvas.isConnected)return;const t=(performance.now()-t0)/1000;items.forEach((o,i)=>{o.cube.rotation.y=t*(o.busy?1.6:.3)+i;o.cube.rotation.x=o.busy?t*.8:.4;o.ring.rotation.x=o.busy?t*2:0;o.ring.position.y=o.busy?Math.sin(t*3)*.25:-.45});r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})()}

/* ── a human head, drawn as a 3D contour scan ── */
function headSurface(th,y){
 // half-width and front/back depth by height: crown, temples, cheeks, jaw, chin
 const up=Math.max(0,1-Math.pow(Math.max(0,y-.02)/.98,2));
 let a=y>-.12?.7*Math.pow(up,.55):.70-.40*Math.pow((-.12-y)/.95,1.25);
 let bf=y>-.12?.82*Math.pow(up,.5):.82-.32*Math.pow((-.12-y)/.95,1.3);
 let bb=y>-.12?.98*Math.pow(up,.48):.98-.68*Math.pow((-.12-y)/.95,1.1);
 a=Math.max(a,.02);bf=Math.max(bf,.02);bb=Math.max(bb,.02);
 const s=Math.sin(th),c=Math.cos(th);let x=a*s,z=(c>0?bf:bb)*c;
 if(c>0){const X=x,f=Math.pow(c,1.4),G=(cx,cy,sx,sy)=>Math.exp(-((X-cx)**2)/sx-((y-cy)**2)/sy);
  z+=f*(.38*Math.exp(-(X*X)/.0055)*Math.min(1,Math.max(0,(.16-y)/.38))*Math.exp(-((y+.2)**2)/.05)
   -.11*G(.24,.12,.010,.008)-.11*G(-.24,.12,.010,.008)
   +.06*Math.exp(-((y-.25)**2)/.004)*Math.exp(-(X*X)/.2)
   +.05*G(.36,-.02,.02,.03)+.05*G(-.36,-.02,.02,.03)
   +.055*Math.exp(-(X*X)/.03-((y+.43)**2)/.0016)-.03*Math.exp(-(X*X)/.04-((y+.475)**2)/.0007)+.045*Math.exp(-(X*X)/.025-((y+.52)**2)/.0018)
   +.07*Math.exp(-(X*X)/.03-((y+.78)**2)/.012))}
 if(Math.abs(s)>.92&&y<.1&&y>-.32)x+=Math.sign(s)*.07*Math.sin((y+.32)/.42*Math.PI);
 return [x,z];
}


/* ── chat with tyson: full screen, opens out of the sidebar card ── */
function chatAnswer(q){
 q=q.toLowerCase();
 if(/need|wait|me\b|block/.test(q))return `Thirteen things are waiting on you. The oldest is <b>pulsecheck#36</b>, a ruling, at 16 days. rcache's real-window loop is idle until you check <b>#336</b>'s live proof. Four branches are ready to land.`;
 if(/fail|red|gate|build/.test(q)){const f=BALL.filter(b=>b.state==='failed');return `${words(f.length)} of the last ${BALL.length} builds are red: ${f.slice(0,4).map(b=>`${b.repo} ${shortWf(b.workflow).split(' ').slice(0,2).join(' ')} (${ago(b.updated)} ago)`).join(', ')}. ${(S.builds.active||[]).length?`Right now ${S.builds.active[0].runner} is running ${S.builds.active[0].repo}'s ${shortWf(S.builds.active[0].workflow)}.`:''}`}
 if(/run|loop|doing|status/.test(q))return BRIEF_HTML;
 if(/learn|brain|improv/.test(q))return `The Brain has three proposals. The strongest: fix rounds run the full gate for one-line changes, <b>38 of 142</b> times, about twelve minutes each. Approving it files an issue for a loop to build.`;
 if(/cost|spend|money|\$/.test(q)){const top=[...S.loops].sort((a,b)=>(b.cost||0)-(a.cost||0)).slice(0,3);return `The costliest runs right now: ${top.map(l=>`${l.repo} ${scopeOf(l)} at <b>$${(l.cost||0).toFixed(2)}</b>`).join(', ')}.`}
 return `I can't answer that yet: this preview has a snapshot, not the hub. Once I'm wired to the hub's API I'll read the loops, builds, transcripts and the Brain to answer.`;
}
function openChat(src){
 let ov=document.getElementById('chat');
 if(!ov){ov=document.createElement('div');ov.id='chat';ov.innerHTML=`<div class="chat-in"><div class="chat-l"><div class="cl-top"><button class="btn ghost" data-act="closechat">Close · esc</button><span class="lab">// tyson · online</span></div><div class="bighead"><canvas id="bighead" aria-label="tyson, speaking"></canvas><svg class="ret" viewBox="0 0 400 400" preserveAspectRatio="xMidYMid meet" aria-hidden="true"><g class="a"><circle cx="200" cy="190" r="170" fill="none" stroke="#dfe9ea" stroke-opacity=".25" stroke-dasharray="2 7"/></g><g class="b"><path d="M200 10a180 180 0 0 1 180 180" fill="none" stroke="#a8efdf" stroke-opacity=".5"/><path d="M200 370a180 180 0 0 1-180-180" fill="none" stroke="#a8efdf" stroke-opacity=".3"/></g></svg></div><div class="wave" id="wave">${'<i></i>'.repeat(96)}</div></div>
  <div class="chat-r"><div class="msgs" id="msgs"></div><div class="sugg">${['What needs me?','Why are the builds red?','What are the loops doing?','What did the Brain learn?','Which run costs the most?'].map(s=>`<button class="pill" data-ask="${s}">${s}</button>`).join('')}</div><form id="askf" class="askf"><input id="askq" autocomplete="off" placeholder="Ask about any loop, build, repo or the Brain…" aria-label="Ask tyson"><button class="btn solid" type="submit">Ask</button></form></div></div>`;
  document.body.appendChild(ov);
  ov.querySelector('#askf').addEventListener('submit',e=>{e.preventDefault();const v=ov.querySelector('#askq').value.trim();if(v){ov.querySelector('#askq').value='';ask(v)}});
  headScene(ov.querySelector('#bighead'));
  say(`Hi. ${BRIEF_HTML}`);
 }
 ov.classList.add('on');
 if(src&&!RM){const a=src.getBoundingClientRect();ov.style.visibility='hidden';morph(a,{left:0,top:0,right:innerWidth,bottom:innerHeight,width:innerWidth,height:innerHeight},{dur:560,label:'tyson'});setTimeout(()=>{ov.style.visibility='visible';ov.animate([{clipPath:'inset(50% 0 50% 0)'},{clipPath:'inset(0 0 0 0)'}],{duration:420,easing:'cubic-bezier(.2,.8,.2,1)'})},440)}
 setTimeout(()=>ov.querySelector('#askq').focus(),700);
}
function closeChat(){const ov=document.getElementById('chat');if(!ov||!ov.classList.contains('on'))return;const card=document.querySelector('.agentcard');
 ov.classList.remove('on');speechSynthesis&&speechSynthesis.cancel&&speechSynthesis.cancel();if(card&&!RM)morph({left:0,top:0,right:innerWidth,bottom:innerHeight,width:innerWidth,height:innerHeight},card.getBoundingClientRect(),{dur:420})}
function addMsg(who,html){const m=document.getElementById('msgs');const d=document.createElement('div');d.className='msg '+who;d.innerHTML=`<span class="lab">${who==='you'?'you':'tyson'}</span><p></p>`;m.appendChild(d);m.scrollTop=m.scrollHeight;return d.querySelector('p')}
function say(html){const p=addMsg('tyson','');const id='m'+Date.now();p.id=id;speaking=true;typeInto(id,html,16,()=>{speaking=false});}
function ask(q){addMsg('you','').textContent=q;setTimeout(()=>say(chatAnswer(q)),350)}
document.addEventListener('keydown',e=>{if(e.key==='Escape')closeChat()});
/* ── tyson's avatar: Spectrum (chosen 2026-11-17 from avatars.html, option E) ── */
const headScene=(()=>{
const TAU=Math.PI*2,RM=matchMedia('(prefers-reduced-motion: reduce)').matches;
const C={mint:[168,239,223],teal:[37,182,169],cyan:[79,214,200],white:[226,246,242],lime:[227,241,166],orange:[238,138,76],sky:[136,211,242]};
const rgba=(c,a)=>`rgba(${c[0]},${c[1]},${c[2]},${a})`;
function rng(seed){return()=>{seed|=0;seed=seed+0x6D2B79F5|0;let t=Math.imul(seed^seed>>>15,1|seed);t=t+Math.imul(t^t>>>7,61|t)^t;return((t^t>>>14)>>>0)/4294967296}}

const WORDS=["SYNC","GATE","LOOP","STEP","OPUS","TRACE","LINK","QUEUE","HOLD","NODE","RUN","FLUX","CAL","REF","SEQ","BUS","ACK","TX","RX","LVL"];
function micro(r){const k=r();if(k<.3)return (r()*0xffff|0).toString(16).toUpperCase().padStart(4,'0')+' '+(r()*0xffff|0).toString(16).toUpperCase().padStart(4,'0');
 if(k<.6)return WORDS[r()*WORDS.length|0]+' '+(r()*99).toFixed(2);if(k<.8)return WORDS[r()*WORDS.length|0]+'.'+WORDS[r()*WORDS.length|0]+' '+(r()*9|0);return '0'+(r()*9|0)+'.'+(r()*99|0)+'.'+(r()*999|0)}

/* ── shared blueprint background, drawn once per canvas size ── */
const BGC={};
function blueprint(w,h,seed,sm){const key=w+'x'+h+'x'+seed+(sm?'s':'');if(BGC[key])return BGC[key];
 const cv=document.createElement('canvas'),d=devicePixelRatio>1?2:1;cv.width=w*d;cv.height=h*d;const c=cv.getContext('2d');c.scale(d,d);const r=rng(seed);
 const g=c.createRadialGradient(w/2,h/2,0,w/2,h/2,Math.max(w,h)*.7);g.addColorStop(0,'#0d2124');g.addColorStop(.55,'#071113');g.addColorStop(1,'#030506');c.fillStyle=g;c.fillRect(0,0,w,h);
 c.lineWidth=.5;
 // dot grid
 c.fillStyle=rgba(C.mint,.05);const sp=sm?8:12;for(let x=sp/2;x<w;x+=sp)for(let y=sp/2;y<h;y+=sp)c.fillRect(x,y,.8,.8);
 // vertical hairlines, some full, some partial
 for(let i=0;i<(sm?18:46);i++){const x=r()*w|0,y0=r()<.5?0:r()*h,y1=r()<.5?h:y0+r()*h*.6;c.strokeStyle=rgba(C.cyan,.03+r()*.09);c.beginPath();c.moveTo(x+.5,y0);c.lineTo(x+.5,y1);c.stroke()}
 for(let i=0;i<(sm?5:12);i++){const y=r()*h|0;c.strokeStyle=rgba(C.cyan,.03+r()*.05);c.beginPath();c.moveTo(r()*w*.3,y+.5);c.lineTo(w-r()*w*.3,y+.5);c.stroke()}
 // schematic blocks with inner rules and corner ticks
 for(let i=0;i<(sm?4:11);i++){const x=r()*w,y=r()*h,bw=20+r()*(sm?40:110),bh=10+r()*(sm?30:70);c.strokeStyle=rgba(C.mint,.06+r()*.07);c.strokeRect(x+.5,y+.5,bw,bh);
  const n=r()*5|0;for(let k=1;k<=n;k++){const yy=y+bh*k/(n+1);c.beginPath();c.moveTo(x+3,yy);c.lineTo(x+bw*(.3+r()*.6),yy);c.stroke()}
  c.strokeStyle=rgba(C.mint,.22);[[x,y,1,1],[x+bw,y,-1,1],[x,y+bh,1,-1],[x+bw,y+bh,-1,-1]].forEach(([px,py,sx,sy])=>{c.beginPath();c.moveTo(px+sx*4,py);c.lineTo(px,py);c.lineTo(px,py+sy*4);c.stroke()})}
 // columns of micro text
 if(!sm){c.font='300 5.2px "JetBrains Mono"';for(let k=0;k<5;k++){const x=r()*w,y0=r()*h*.5,rows=10+r()*40|0,a=.10+r()*.12;c.fillStyle=rgba(C.mint,a);for(let j=0;j<rows;j++)c.fillText(micro(r),x,y0+j*6.5)}}
 // dimension lines with end ticks and a label
 for(let i=0;i<(sm?2:7);i++){const x=r()*w*.8,y=r()*h,l=30+r()*120;c.strokeStyle=rgba(C.mint,.14);c.beginPath();c.moveTo(x,y);c.lineTo(x+l,y);c.moveTo(x,y-3);c.lineTo(x,y+3);c.moveTo(x+l,y-3);c.lineTo(x+l,y+3);c.stroke();
  if(!sm){c.fillStyle=rgba(C.mint,.24);c.font='300 5.5px "JetBrains Mono"';c.fillText((l/10).toFixed(2),x+l/2-6,y-3)}}
 // small crosshair circles
 for(let i=0;i<(sm?2:8);i++){const x=r()*w,y=r()*h,rad=4+r()*10;c.strokeStyle=rgba(C.mint,.12);c.beginPath();c.arc(x,y,rad,0,TAU);c.moveTo(x-rad-3,y);c.lineTo(x+rad+3,y);c.moveTo(x,y-rad-3);c.lineTo(x,y+rad+3);c.stroke()}
 // vertical barcode strips like data columns
 if(!sm)for(let k=0;k<3;k++){const x=r()*w,y0=r()*h*.4,hh=40+r()*h*.4;for(let j=0;j<hh;j+=2){if(r()<.55)continue;c.fillStyle=rgba(C.mint,.05+r()*.08);c.fillRect(x,y0+j,4+r()*16,1)}}
 // vignette
 const v=c.createRadialGradient(w/2,h/2,Math.min(w,h)*.3,w/2,h/2,Math.max(w,h)*.75);v.addColorStop(0,'rgba(0,0,0,0)');v.addColorStop(1,'rgba(0,0,0,.6)');c.fillStyle=v;c.fillRect(0,0,w,h);
 return BGC[key]=cv}


/* ── drawing helpers ── */
function ln(c,x0,y0,x1,y1){c.beginPath();c.moveTo(x0,y0);c.lineTo(x1,y1);c.stroke()}
function ring(c,x,y,r,a0=0,a1=TAU){c.beginPath();c.arc(x,y,r,a0,a1);c.stroke()}
function glow(c,draw,col,a,w){c.save();c.globalCompositeOperation='lighter';c.strokeStyle=rgba(col,a*.16);c.lineWidth=w*4;draw();c.strokeStyle=rgba(col,a*.3);c.lineWidth=w*2;draw();c.restore();c.strokeStyle=rgba(col,a);c.lineWidth=w;draw()}
function ticks(c,x,y,r,n,len,{rot=0,major=0,mlen=0,a0=0,a1=TAU,col=C.mint,alpha=.6,lw=1}={}){c.strokeStyle=rgba(col,alpha);c.lineWidth=lw;c.beginPath();
 for(let i=0;i<n;i++){const a=rot+i/n*TAU;let rel=((a-a0)%TAU+TAU)%TAU;if(rel>((a1-a0+TAU)%TAU||TAU))continue;const L=major&&i%major===0?mlen:len;c.moveTo(x+Math.cos(a)*r,y+Math.sin(a)*r);c.lineTo(x+Math.cos(a)*(r+L),y+Math.sin(a)*(r+L))}c.stroke()}
function sector(c,x,y,r0,r1,a0,a1){c.beginPath();c.arc(x,y,r1,a0,a1);c.arc(x,y,r0,a1,a0,true);c.closePath()}
function txt(c,s,x,y,{size=6,col=C.mint,a=.6,align='left',font='"JetBrains Mono"',w=300,ls=0}={}){c.font=`${w} ${size}px ${font}`;c.fillStyle=rgba(col,a);c.textAlign=align;if('letterSpacing' in c)c.letterSpacing=ls+'px';c.fillText(s,x,y);if('letterSpacing' in c)c.letterSpacing='0px';c.textAlign='left'}
function arcText(c,s,x,y,r,a,{size=6,col=C.mint,alpha=.6}={}){c.save();c.font=`300 ${size}px "JetBrains Mono"`;c.fillStyle=rgba(col,alpha);c.textAlign='center';const step=size*.7/r;let ang=a-step*(s.length-1)/2;for(const ch of s){c.save();c.translate(x+Math.cos(ang)*r,y+Math.sin(ang)*r);c.rotate(ang+Math.PI/2);c.fillText(ch,0,0);c.restore();ang+=step}c.restore()}
function brackets(c,x,y,w,h,s,col=C.mint,a=.55){c.strokeStyle=rgba(col,a);c.lineWidth=1;c.beginPath();
 c.moveTo(x,y+s);c.lineTo(x,y);c.lineTo(x+s,y);c.moveTo(x+w-s,y);c.lineTo(x+w,y);c.lineTo(x+w,y+s);c.moveTo(x+w,y+h-s);c.lineTo(x+w,y+h);c.lineTo(x+w-s,y+h);c.moveTo(x+s,y+h);c.lineTo(x,y+h);c.lineTo(x,y+h-s);c.stroke()}
const sp=(i,n,t,v)=>{const x=i/n;return v*(.35+.65*Math.abs(Math.sin(x*23+t*7.1)*Math.sin(x*9-t*3.3)+.4*Math.sin(x*51+t*11)))}
function hudFrame(c,w,h,t,sm,label){if(sm)return;brackets(c,10,10,w-20,h-20,14,C.mint,.4);
 txt(c,label,18,24,{size:7,a:.7,ls:2});txt(c,'TY-OS · '+new Date(Date.UTC(0,0,0,0,0,t|0)).toISOString().slice(11,19),w-18,24,{size:7,a:.5,align:'right'});
 c.strokeStyle=rgba(C.mint,.3);for(let i=0;i<40;i++){const y=50+i*((h-100)/40);ln(c,10,y,i%5?13:17,y)}for(let i=0;i<60;i++){const x=40+i*((w-80)/60);ln(c,x,h-10,x,h-(i%5?13:17))}}


/* ── E · SPECTRUM: a radial voice field inside layered dials ── */
const PEAK=new Float32Array(240);
function E(c,w,h,t,v,sm){const cx=w/2,cy=h/2,R=Math.min(w,h)*(sm?.42:.38),N=sm?120:240;
 // nested dials, each its own dash pattern and speed
 [[.30,[1,2],.2],[.34,[6,3],-.1],[.38,[1,5],.05],[.42,[12,2,2,2],-.06]].forEach(([k,d,s],i)=>{c.save();c.translate(cx,cy);c.rotate(t*s);c.setLineDash(d);c.strokeStyle=rgba(i%2?C.mint:C.cyan,.35);c.lineWidth=.8;ring(c,0,0,R*k);c.restore()});c.setLineDash([]);
 // hex lattice core
 c.save();c.beginPath();c.arc(cx,cy,R*.27,0,TAU);c.clip();c.strokeStyle=rgba(C.teal,.25);c.lineWidth=.5;const hs=sm?5:7;
 for(let y=-R*.3;y<R*.3;y+=hs*1.5)for(let x=-R*.3;x<R*.3;x+=hs*1.732){const ox=((y/(hs*1.5)|0)%2)*hs*.866;c.beginPath();for(let k=0;k<6;k++){const a=k/6*TAU+Math.PI/6;c.lineTo(cx+x+ox+Math.cos(a)*hs*.55,cy+y+Math.sin(a)*hs*.55)}c.closePath();c.stroke()}c.restore();
 const gc=c.createRadialGradient(cx,cy,0,cx,cy,R*.28);gc.addColorStop(0,rgba(C.mint,.10+v*.25));gc.addColorStop(1,'rgba(0,0,0,0)');c.fillStyle=gc;c.beginPath();c.arc(cx,cy,R*.28,0,TAU);c.fill();
 if(!sm){txt(c,'TYSON',cx,cy-2,{size:11,a:.95,align:'center',font:'"Titillium Web"',w:300,ls:5});txt(c,v>.3?'SPEAKING':'LISTENING',cx,cy+12,{size:6,a:.6,align:'center',col:v>.3?C.orange:C.mint,ls:2})}
 // radial bars with peak hold
 const r0=R*.48;c.lineWidth=sm?1:1.2;for(let i=0;i<N;i++){const a=i/N*TAU-Math.PI/2,lv=Math.max(.03+.02*Math.sin(i*.3+t*2),sp(i,N,t,v)),L=R*.36*lv;
  PEAK[i]=Math.max(PEAK[i]*.985,lv);const ca=Math.cos(a),sa=Math.sin(a);
  c.strokeStyle=rgba(i%20===0?C.white:C.mint,.35+lv*.6);ln(c,cx+ca*r0,cy+sa*r0,cx+ca*(r0+L),cy+sa*(r0+L));
  c.strokeStyle=rgba(C.teal,.4);ln(c,cx+ca*r0*.97,cy+sa*r0*.97,cx+ca*(r0*.97-L*.25),cy+sa*(r0*.97-L*.25));
  if(!sm&&PEAK[i]>.25){const pr=r0+R*.36*PEAK[i]+3;c.fillStyle=rgba(C.orange,.8);c.fillRect(cx+ca*pr-.8,cy+sa*pr-.8,1.6,1.6)}}
 glow(c,()=>ring(c,cx,cy,r0),C.cyan,.8,sm?.8:1.4);
 // outer degree dial with moving markers
 ticks(c,cx,cy,R*.9,360,2.5,{major:15,mlen:7,alpha:.4,lw:.6});glow(c,()=>ring(c,cx,cy,R*.88),C.mint,.55,1);
 for(let k=0;k<3;k++){const a=t*(.3+k*.17)+k*2;c.fillStyle=rgba([C.lime,C.orange,C.mint][k],.9);c.beginPath();c.moveTo(cx+Math.cos(a)*R*.86,cy+Math.sin(a)*R*.86);c.lineTo(cx+Math.cos(a-.03)*R*.82,cy+Math.sin(a-.03)*R*.82);c.lineTo(cx+Math.cos(a+.03)*R*.82,cy+Math.sin(a+.03)*R*.82);c.fill()}
 if(!sm){for(let k=0;k<24;k++)arcText(c,String(k*15),cx,cy,R*1.0,k/24*TAU-Math.PI/2,{size:6,alpha:k%2?.3:.55});
  const segs=[[.1,.5,C.mint],[.62,.9,C.cyan],[1.2,1.3,C.orange],[2.2,2.9,C.mint],[3.4,4.0,C.cyan],[4.6,5.3,C.mint]];segs.forEach(([a0,a1,col])=>{c.strokeStyle=rgba(col,.75);c.lineWidth=3;ring(c,cx,cy,R*1.1,a0-t*.05,a1-t*.05)});
  c.strokeStyle=rgba(C.mint,.2);c.lineWidth=.6;ring(c,cx,cy,R*1.16);
  txt(c,'BAND 20 Hz – 20 kHz',22,40,{size:6.5,a:.55});txt(c,'GAIN '+(v*12).toFixed(1)+' dB',22,52,{size:6.5,a:.9,col:C.lime})}
 hudFrame(c,w,h,t,sm,'TYSON · VOICE')}


 return function(canvas,opt={}){if(!canvas)return;let v=0;const t0=performance.now(),seed=53;
  (function frame(){if(!canvas.isConnected)return;const w=canvas.clientWidth,h=canvas.clientHeight;
   if(w&&h){const sm=!!opt.small||w<260,d=Math.min(2,devicePixelRatio||1);if(canvas.width!==Math.round(w*d)||canvas.height!==Math.round(h*d)){canvas.width=Math.round(w*d);canvas.height=Math.round(h*d)}
    const t=RM?3.2:(performance.now()-t0)/1000,target=speaking?(.45+.55*Math.abs(Math.sin(t*8.3)*Math.sin(t*3.1+1)+.3*Math.sin(t*17))):0;v+=(Math.min(1,target)-v)*(target>v?.35:.12);
    const c=canvas.getContext('2d');c.setTransform(d,0,0,d,0,0);c.drawImage(blueprint(w,h,seed,sm),0,0,w,h);c.lineCap='round';E(c,w,h,t,v,sm)}
   if(!RM)requestAnimationFrame(frame)})()}
})();
/* ── settings: palette, scan sweep, background texture, motion ── */
const PREF={pal:'teal',sweep:'on',texture:'on',motion:'full',retro:'off',font:'titillium',mono:'jetbrains'};
/* fonts: loaded only when picked (or when Settings opens, so each button shows its own face) */
const FONTS={titillium:['Titillium Web',null,'Titillium'],jura:['Jura','Jura:wght@300;400;600','Jura'],michroma:['Michroma','Michroma','Michroma'],oxanium:['Oxanium','Oxanium:wght@200;300;400;600','Oxanium'],chakra:['Chakra Petch','Chakra+Petch:wght@300;400;600','Chakra Petch'],tektur:['Tektur','Tektur:wght@400;600','Tektur'],syncopate:['Syncopate','Syncopate:wght@400;700','Syncopate'],rajdhani:['Rajdhani','Rajdhani:wght@300;400;600','Rajdhani'],iosevka:['Iosevka','@iosevka','Iosevka']};
const MONOS={jetbrains:['JetBrains Mono',null,'JetBrains Mono'],iosevka:['Iosevka','@iosevka','Iosevka'],sharetech:['Share Tech Mono','Share+Tech+Mono','Share Tech Mono']};
function addCss(h){if(document.querySelector(`link[href="${h}"]`))return;const l=document.createElement('link');l.rel='stylesheet';l.href=h;document.head.appendChild(l)}
function loadFont(spec){/* nothing remote: the faces are vendored in fonts.css; the four it lacks fall back until Task 12 */}
function CALM(){return PREF.motion==='calm'}
try{Object.assign(PREF,JSON.parse(localStorage.getItem('tyson-prefs')||'{}'))}catch(e){}
function applyPrefs(){const b=document.body;['p-amber','p-graphite','p-arc','p-blueprint','p-nebula','p-void','p-glass'].forEach(c=>b.classList.remove(c));if(PREF.pal!=='teal')b.classList.add('p-'+PREF.pal);
 b.classList.toggle('no-sweep',PREF.sweep==='off');b.classList.toggle('no-texture',PREF.texture==='off');b.classList.toggle('calm',PREF.motion==='calm');b.classList.toggle('retro',PREF.retro==='on');
 const F=FONTS[PREF.font]||FONTS.titillium,Mo=MONOS[PREF.mono]||MONOS.jetbrains;loadFont(F[1]);loadFont(Mo[1]);
 document.documentElement.style.setProperty('--t',`"${F[0]}",system-ui,sans-serif`);document.documentElement.style.setProperty('--mono',`"${Mo[0]}",ui-monospace,monospace`);
 try{localStorage.setItem('tyson-prefs',JSON.stringify(PREF))}catch(e){}}
applyPrefs();
function settingsModal(keep){Object.values(FONTS).concat(Object.values(MONOS)).forEach(f=>loadFont(f[1]));const fseg=(k,L)=>`<span class="segc fonts">${Object.entries(L).map(([v,f])=>`<button data-set="${k}:${v}" class="${PREF[k]===v?'on':''}" style="font-family:'${f[0]}'">${f[2]}</button>`).join('')}</span>`;const seg=(k,opts)=>`<span class="segc">${opts.map(([v,l,sw])=>`<button data-set="${k}:${v}" class="${PREF[k]===v?'on':''}">${sw?`<i class="sw" style="background:${sw}"></i>`:''}${l}</button>`).join('')}</span>`;
 const body=`<h2>Settings</h2><div class="setg">
 <span class="lab">Colours</span>${seg('pal',[['teal','Teal','#a8efdf'],['amber','Amber','#ee8a4c'],['graphite','Graphite','#b9c0c4'],['arc','Arc','#19b8e6'],['blueprint','Blueprint','#ff5468'],['nebula','Nebula','#6c5cff'],['void','Void','#9fd8db'],['glass','Glass','#4f8fd0']])}
 <p>Lines, accents and text. Loop, build and role colours stay the same so they keep their meaning.</p>
 <span class="lab">Font</span>${fseg('font',FONTS)}
 <p>Titles, labels and big numbers.</p>
 <span class="lab">Code font</span>${fseg('mono',MONOS)}
 <p>Issue numbers, times, commands and small readouts.</p>
 <span class="lab">Retro screen</span>${seg('retro',[['off','Off'],['on','Glow and scanlines']])}
 <p>One layer over everything: glow, scanlines, a phosphor grain, darker corners and a slow rolling band.</p>
 <span class="lab">Scan line</span>${seg('sweep',[['on','On'],['off','Off']])}
 <p>The faint line that runs down each pane.</p>
 <span class="lab">Background</span>${seg('texture',[['on','Dots and scanlines'],['off','Plain']])}
 <span class="lab">Motion</span>${seg('motion',[['full','Full'],['calm','Calm']])}
 <p>Calm: details and pages simply fade in. Nothing flies, cascades, sweeps or powers on, and looping animations stop.</p></div>`;
 if(keep&&$('#scrim').classList.contains('on')){$('#modal .mb').innerHTML=body;return}
 modal({title:'Settings',ex:'this browser',body})}
/* ── the chosen heads (heads.html L4 and B2): driven by what is running ── */
function gyroScene(canvas){if(!HAS3||!canvas)return;SK.set(canvas,lanesKey());const {r,sc,cam}=miniRenderer(canvas,4.4);cam.position.set(0,1.1,4.4);cam.lookAt(0,0,0);
 const LM=(c,o)=>new THREE.LineBasicMaterial({color:c,transparent:true,opacity:o});const circ=(rad,c,o)=>{const p=[];for(let i=0;i<=96;i++){const a=i/96*Math.PI*2;p.push(new THREE.Vector3(Math.cos(a)*rad,0,Math.sin(a)*rad))}return new THREE.Line(new THREE.BufferGeometry().setFromPoints(p),LM(c,o))};
 const root=new THREE.Group();sc.add(root);const frame=circ(1.55,0xa8efdf,.25);frame.rotation.x=Math.PI/2;root.add(frame);
 const core=new THREE.Group();for(let k=-2;k<=2;k++){const c1=circ(Math.cos(k/3*Math.PI/2)*.38,0xa8efdf,.4);c1.position.y=Math.sin(k/3*Math.PI/2)*.38;core.add(c1)}for(let k=0;k<6;k++){const c2=circ(.38,0xa8efdf,.3);c2.rotation.z=Math.PI/2;c2.rotation.y=k/6*Math.PI;core.add(c2)}root.add(core);
 const run=RUN.length,AX=['x','y','z'],gims=RUN.map((l,i)=>{const col=parseInt(colorOf(l).slice(1),16),g=circ(1.35-i*.13,col,.85);g.rotation.x=Math.PI/2;const w=new THREE.Group();w.add(g);
  const bead=new THREE.LineSegments(new THREE.WireframeGeometry(new THREE.SphereGeometry(.05,6,4)),LM(col,1));bead.position.set(1.35-i*.13,0,0);g.add(bead);root.add(w);return {w,g,ax:AX[i%3],sp:.5+i*.17}});
 IDLE.forEach((l,i)=>{const m=new THREE.Mesh(new THREE.BoxGeometry(.05,.16,.05),new THREE.MeshBasicMaterial({color:0xd7a658}));const a=-Math.PI/2+i*.3;m.position.set(Math.cos(a)*1.55,0,Math.sin(a)*1.55);root.add(m)});
 core.children.forEach(x=>x.material.opacity=run?.25+run*.06:.1);let last=performance.now();
 (function loop(now){if(!canvas.isConnected)return;const dt=Math.min(.05,(now-last)/1000);last=now;gims.forEach(o=>{o.w.rotation[o.ax]+=dt*o.sp;o.g.rotation.z+=dt*o.sp*1.6});core.rotation.y+=dt*(run?.4:0);r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})(last)}
function towersScene(canvas){if(!HAS3||!canvas)return;SK.set(canvas,runnersKey());const {r,sc,cam}=miniRenderer(canvas,5.2);cam.position.set(0,2.4,5.2);cam.lookAt(0,0,0);
 const LM=(c,o)=>new THREE.LineBasicMaterial({color:c,transparent:true,opacity:o}),edges=(geo,c,o)=>new THREE.LineSegments(new THREE.EdgesGeometry(geo),LM(c,o));
 const root=new THREE.Group();sc.add(root);const grid=new THREE.GridHelper(4,16,0x3a5a62,0x1e3036);grid.position.y=-.86;grid.material.depthWrite=false;grid.renderOrder=-1;root.add(grid);
 const runners=S.builds.runners||[],n=Math.max(1,runners.length),act=S.builds.active||[];
 const tw=runners.map((ru,i)=>{const g=new THREE.Group(),ghost=edges(new THREE.BoxGeometry(.5,1.3,.5),0xa8efdf,ru.busy?.25:.4);ghost.position.y=-.05;g.add(ghost);
  const layers=[];for(let k=0;k<8;k++){const l=edges(new THREE.BoxGeometry(.5,.14,.5),0xe59039,.9);l.position.y=-.63+k*.16;l.visible=false;g.add(l);layers.push(l)}
  const scan=new THREE.Mesh(new THREE.PlaneGeometry(.8,.8),new THREE.MeshBasicMaterial({color:0xe59039,transparent:true,opacity:.18,side:THREE.DoubleSide,depthWrite:false}));scan.rotation.x=-Math.PI/2;scan.visible=!!ru.busy;g.add(scan);
  g.position.x=(i-(n-1)/2)*.9;root.add(g);
  const b=act.find(x=>x.runner===ru.name),past=b?(S.builds.history||[]).filter(h=>h.repo===b.repo&&h.workflow===b.workflow):[],typ=past.length?past.reduce((a,h)=>a+(h.updated-h.started),0)/past.length:20*60000;
  return {g,layers,scan,busy:!!ru.busy,b,typ,name:ru.name}});
 const t0=performance.now();let last=t0;
 (function loop(now){if(!canvas.isConnected)return;const dt=Math.min(.05,(now-last)/1000);last=now;const busyN=tw.filter(o=>o.busy).length;
  tw.forEach(o=>{if(!o.busy)return;const el=(o.b?S.at-o.b.started:0)+(now-t0),p=Math.min(.97,el/o.typ),h=Math.floor(p*8);o.layers.forEach((l,k)=>l.visible=k<=h);o.scan.position.y=-.63+(p*8)*.16+Math.sin(now/300)*.03});
  root.rotation.y+=dt*(busyN?.15:0);r.render(sc,cam);if(!RM)requestAnimationFrame(loop)})(t0)}
return {redraw};
}
