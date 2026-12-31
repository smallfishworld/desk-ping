export const ADMIN_HTML = String.raw`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="dark">
<title>DeskPing · 网关管理控制台</title>
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<link rel="icon" href="/favicon.ico">
<style>
:root{
  color-scheme:dark;color-scheme:only dark;
  --bg:#070709;--bg-elev:#0d0e12;--surface:#131419;--surface-2:#191b23;--field:#090a0d;
  --line:#23252e;--line-strong:#2e3140;--control:#323648;
  --text:#f4f4f5;--muted:#9194a1;--accent:#60a5fa;--accent-strong:#3b82f6;
  --action:linear-gradient(135deg,#0ea5e9,#3b82f6 50%,#6366f1);--action-hover:linear-gradient(135deg,#38bdf8,#4f86f7 50%,#7679f5);
  --danger:#fca5a5;--danger-bg:rgba(153,27,27,.42);--success:#86efac;--success-bg:rgba(22,101,52,.42);
  --warning:#fde68a;--warning-bg:rgba(146,64,14,.42);--waiting:#c7d2fe;
  --topbar-h:60px;--sidebar-w:224px;--radius:12px;--radius-sm:8px;
  font:14px/1.55 "Microsoft YaHei UI","PingFang SC",system-ui,-apple-system,sans-serif;
  color:var(--text);background:var(--bg);accent-color:var(--accent)
}
*,*::before,*::after{box-sizing:border-box}
body,h1,h2,h3,p,dl,dd,pre{margin:0}
body{
  min-block-size:100vh;min-block-size:100dvh;
  background:radial-gradient(880px 380px at 14% -6%,rgba(56,189,248,.07),transparent 62%),
             radial-gradient(760px 360px at 88% 4%,rgba(99,102,241,.10),transparent 58%),
             linear-gradient(160deg,#070709 0%,#0d0e12 52%,#08080b 100%);
}
[hidden]{display:none!important}
button,input,select,textarea{font:inherit}
summary{color:var(--text);cursor:pointer}
button,input:not([type=checkbox]):not([type=radio]),select{
  min-block-size:40px;border:1px solid var(--control);border-radius:var(--radius-sm);
}
input:not([type=checkbox]):not([type=radio]),select{
  min-inline-size:0;inline-size:100%;padding:7px 11px;background:var(--field);color:var(--text);
  transition:border-color .15s ease,box-shadow .15s ease
}
input:not([type=checkbox]):not([type=radio]):focus,select:focus{
  border-color:var(--accent);box-shadow:0 0 0 3px rgba(91,155,255,.18);outline:none
}
input::placeholder{color:var(--muted);opacity:.78}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
button{
  display:inline-flex;align-items:center;justify-content:center;gap:6px;
  background:var(--action);color:#fff;padding:7px 15px;border-color:rgba(147,197,253,.45);
  font-weight:600;cursor:pointer;white-space:nowrap;transition:background .15s ease,transform .1s ease
}
button:hover:not(:disabled){background:var(--action-hover)}
button:active:not(:disabled){transform:translateY(1px)}
button:disabled,button[aria-disabled="true"]{opacity:.55;cursor:not-allowed}
button.secondary{color:var(--text);background:linear-gradient(180deg,#1e1f27,#16171e);border-color:var(--line-strong)}
button.secondary:hover:not(:disabled){background:#242632}
button.ghost{color:var(--muted);background:transparent;border-color:transparent}
button.ghost:hover:not(:disabled){color:var(--text);background:rgba(255,255,255,.06)}
button.danger{color:var(--danger);background:var(--danger-bg);border-color:rgba(253,164,175,.35)}
button.danger:hover:not(:disabled){background:#49222f}
fieldset{min-inline-size:0;margin:0;padding:0;border:0}
label{display:grid;gap:5px;font-size:.86rem;font-weight:600;color:#dbe5f5}
.muted,small{color:var(--muted)}
code,pre{font-family:ui-monospace,"SFMono-Regular",Consolas,"Liberation Mono",monospace}
code{font-size:.87em;background:var(--surface-2);color:#bae6fd;border-radius:5px;padding:2px 6px}
a{color:#7dd3fc;text-decoration:none}
a:hover{text-decoration:underline}

/* Top bar */
.topbar{
  position:sticky;inset-block-start:0;z-index:20;
  block-size:var(--topbar-h);
  background:rgba(13,14,18,.90);
  backdrop-filter:blur(12px);
  border-block-end:1px solid var(--line)
}
.topbar-inner{
  block-size:100%;padding-inline:clamp(14px,2.4vw,28px);
  display:flex;align-items:center;justify-content:space-between;gap:12px
}
.brand{display:flex;align-items:center;gap:10px;font-weight:700;font-size:1.02rem;letter-spacing:.01em}
.brand small{display:block;font-size:.73rem;font-weight:500;color:var(--muted);line-height:1.1}
.glyph{
  inline-size:34px;block-size:34px;flex:none;display:grid;place-items:center;
  border-radius:9px;background:linear-gradient(135deg,#0ea5e9,#3b82f6 52%,#6366f1);
  box-shadow:0 4px 14px rgba(59,130,246,.28);color:#fff
}
.glyph svg{inline-size:20px;block-size:20px;display:block}
.bar-actions{display:flex;flex-wrap:wrap;align-items:center;justify-content:flex-end;gap:8px 10px;min-inline-size:0}
.bar-actions button{min-block-size:34px;padding:4px 11px;font-size:.83rem}
.pill{
  display:inline-flex;align-items:center;gap:6px;padding:4px 10px;border-radius:999px;
  font-size:.77rem;font-weight:600;background:var(--surface-2);border:1px solid var(--line);color:var(--muted)
}
.pill.live{color:#a7f3d0;border-color:rgba(110,231,183,.3);background:rgba(17,49,39,.65)}
.protocol{font-size:.77rem;color:var(--muted)}

/* Auth screen */
.auth-wrap{
  inline-size:min(100%,460px);min-block-size:100vh;min-block-size:100dvh;margin-inline:auto;
  padding:16px;display:grid;grid-template-columns:minmax(0,1fr);align-items:center;align-items:safe center
}
.auth-panel{
  min-inline-size:0;background:var(--surface);border:1px solid var(--line-strong);
  border-radius:16px;padding:clamp(20px,5vw,32px);
  box-shadow:0 24px 60px rgba(0,0,0,.45)
}
.auth-brand{display:flex;align-items:center;gap:10px;color:var(--text);font-size:1.05rem;font-weight:700;margin-bottom:12px}
.auth-exit{inline-size:100%;margin-block-start:10px;min-block-size:38px}
#plainHttpNotice{
  font-size:.82rem;padding:8px 11px;margin-bottom:14px;border-radius:var(--radius-sm);
  background:rgba(51,38,19,.48);border:1px solid rgba(252,211,77,.25);color:#fde68a
}
.auth-panel h1{font-size:1.45rem;margin-bottom:4px}
.auth-form{margin-block-start:16px}
.auth-form fieldset{display:grid;gap:12px}
.auth-foot{border-block-start:1px solid var(--line);padding-block-start:12px;margin-block-start:16px;color:var(--muted);font-size:.83rem;overflow-wrap:anywhere}

/* Status messages */
.msg{margin-block-start:8px;font-size:.86rem;overflow-wrap:anywhere}
.msg:empty{margin:0}
.msg.err{color:var(--danger);background:var(--danger-bg);border:1px solid rgba(253,164,175,.28);padding:8px 11px;border-radius:var(--radius-sm)}
.msg.err:empty{padding:0;border:0}
.msg.ok{color:var(--success);background:rgba(17,49,39,.55);border:1px solid rgba(110,231,183,.25);padding:7px 11px;border-radius:var(--radius-sm)}
.msg.info{color:var(--muted)}
.console-status:not(:empty){margin-block-end:12px}

/* App Shell: Sidebar + Main Content */
.console{
  display:grid;grid-template-columns:var(--sidebar-w) minmax(0,1fr);
  min-block-size:calc(100dvh - var(--topbar-h));
}
.sidebar{
  background:rgba(15,23,42,.68);border-inline-end:1px solid var(--line);
  padding:16px 12px;display:flex;flex-direction:column;gap:4px;
  position:sticky;inset-block-start:var(--topbar-h);block-size:calc(100dvh - var(--topbar-h));
  overflow-y:auto
}
.nav-group{font-size:.72rem;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:var(--muted);padding:10px 10px 4px}
.nav-item{
  display:flex;align-items:center;justify-content:flex-start;gap:9px;
  inline-size:100%;min-block-size:39px;padding:8px 12px;border-radius:9px;
  border:1px solid transparent;background:transparent;color:var(--muted);
  font-weight:600;font-size:.9rem;text-align:left;cursor:pointer
}
.nav-item:hover:not(:disabled){background:rgba(255,255,255,.05);color:var(--text)}
.nav-item[aria-current="page"]{
  background:linear-gradient(90deg,rgba(37,99,235,.22),rgba(14,165,233,.1));
  border-color:rgba(91,155,255,.35);color:#fff
}
.nav-dot{inline-size:7px;block-size:7px;border-radius:50%;background:currentColor;opacity:.75;flex:none}
.sidebar-foot{margin-block-start:auto;padding:12px 10px 4px;border-block-start:1px solid var(--line);font-size:.78rem;color:var(--muted)}

.workspace{
  --workspace-pad:clamp(14px,2.2vw,24px);
  min-inline-size:0;padding:var(--workspace-pad) clamp(14px,2.4vw,28px) var(--workspace-pad);
  max-inline-size:1440px;inline-size:100%;margin-inline:auto
}
.view{display:grid;gap:16px}
.view-head{display:flex;flex-wrap:wrap;align-items:flex-end;justify-content:space-between;gap:8px 16px}
.view-head h1{font-size:1.25rem;font-weight:700;letter-spacing:-.01em}
.view-head p{font-size:.86rem;color:var(--muted)}

/* Panels & Metrics */
.panel{
  min-inline-size:0;background:var(--surface);border:1px solid var(--line);
  border-radius:var(--radius);padding:16px 18px;
  box-shadow:0 8px 24px rgba(0,0,0,.22)
}
.panel h2{font-size:1rem;font-weight:700;line-height:1.35;margin-block-end:6px}
.panel>.muted{font-size:.85rem;margin-block-end:10px}
.grid-2{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px;align-items:start}
.grid-split{display:grid;grid-template-columns:minmax(0,1.25fr) minmax(0,1fr);gap:16px;align-items:start}

.console-heading{outline:none}
.metrics{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;font-variant-numeric:tabular-nums}
.metric-card{
  background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);
  padding:14px 16px;display:grid;gap:4px
}
.metric-card dt{color:var(--muted);font-size:.8rem;font-weight:600}
.metric-card dd{font-size:1.45rem;font-weight:750;line-height:1.2;color:#fff}
.metric-card dd.port-val{font-size:.95rem;font-weight:650;color:#bae6fd;line-height:1.35}

/* Cards & Forms */
.card-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 12px;margin-block-end:10px}
.card-head h2{margin:0}
.refresh-tools,.section-actions{display:flex;align-items:center;flex-wrap:wrap;gap:8px}
.refresh-tools button,.section-actions button{min-block-size:33px;padding:4px 11px;font-size:.82rem}
.freshness{font-size:.77rem;color:var(--muted)}
.section-bar{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 12px;margin-block-end:8px}
.section-bar h2{margin:0}
.row{display:flex;flex-wrap:wrap;align-items:end;gap:10px 12px}
.row label:not(.check){min-inline-size:0;flex:1 1 130px}
.row label.grow:not(.check){flex-basis:190px}
.row .check{display:flex;align-items:center;gap:7px;min-block-size:40px;font-weight:600;font-size:.87rem}
.check input{inline-size:17px;block-size:17px;margin:0}
.stack{display:grid;gap:12px}

/* Tables */
.table-scroll,.log,.code-block{
  min-inline-size:0;max-inline-size:100%;margin-block-start:8px;border:1px solid var(--line);
  border-radius:var(--radius-sm);overflow:auto;scrollbar-gutter:stable;
  overscroll-behavior:contain;background:var(--field)
}
.table-scroll{max-block-size:max(180px,60vh);max-block-size:max(180px,60dvh)}
#agents.table-scroll,#queue.table-scroll{max-block-size:max(180px,48vh);max-block-size:max(180px,48dvh)}
table{inline-size:100%;min-inline-size:320px;border-collapse:separate;border-spacing:0;text-align:left;font-size:.84rem}
th,td{padding:8px 10px;border-block-end:1px solid var(--line);vertical-align:top;overflow-wrap:anywhere}
thead{position:sticky;inset-block-start:0;z-index:1}
th{background:var(--surface-2);color:var(--text);white-space:nowrap;font-weight:650;font-size:.8rem}
tbody tr:hover{background:rgba(255,255,255,.03)}
tbody tr:last-child td{border-block-end:0}
.table-badge{
  display:inline-flex;align-items:center;padding:2px 8px;border-radius:999px;
  font-size:.76rem;font-weight:650;white-space:nowrap;background:var(--surface-2);color:var(--muted)
}
.table-badge.good{color:var(--success);background:var(--success-bg)}
.table-badge.waiting{color:var(--waiting);background:rgba(37,99,235,.22)}
.table-badge.warn{color:var(--warning);background:var(--warning-bg)}
.table-badge.err{color:var(--danger);background:var(--danger-bg)}
.empty{padding:16px 14px;color:var(--muted);font-size:.86rem;text-align:center}

/* API Guide & Virtual Test Inbox */
.endpoint-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:10px;margin-block:10px}
.endpoint-item{background:var(--field);border:1px solid var(--line);border-radius:var(--radius-sm);padding:10px 12px}
.endpoint-item small{display:block;font-size:.75rem;margin-block-end:3px}
.endpoint-item code{display:block;background:transparent;padding:0;font-size:.85rem;overflow-wrap:anywhere}
.code-tabs{display:flex;flex-wrap:wrap;gap:6px;margin-block:10px 0}
.code-tab{min-block-size:32px;padding:4px 12px;font-size:.81rem;background:var(--surface-2);border-color:var(--line);color:var(--muted)}
.code-tab[aria-pressed="true"]{background:var(--action);border-color:var(--accent);color:#fff}
.code-block{padding:12px 14px;font-size:12.5px;line-height:1.55;color:#dbeafe;white-space:pre;overflow-x:auto}
.inbox-list{display:grid;gap:8px;margin-block-start:10px;max-block-size:max(180px,55vh);max-block-size:max(180px,55dvh);overflow-y:auto;scrollbar-gutter:stable}
.inbox-card{
  background:var(--field);border:1px solid var(--line);border-inline-start:3px solid var(--accent);
  border-radius:var(--radius-sm);padding:10px 12px;display:grid;gap:4px
}
.inbox-card.level-success{border-inline-start-color:var(--success)}
.inbox-card.level-warning{border-inline-start-color:var(--warning)}
.inbox-card.level-error{border-inline-start-color:var(--danger)}
.inbox-meta{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px;font-size:.77rem;color:var(--muted)}
.inbox-title{font-weight:700;font-size:.92rem;color:#fff}
.inbox-body{font-size:.84rem;color:#cbd5e1;white-space:pre-wrap;overflow-wrap:anywhere}

/* Sender list & Key box */
.sender-list{display:grid;gap:8px;margin-block-start:12px}
.sender-row{
  display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px;
  padding:10px 12px;background:var(--field);border:1px solid var(--line);border-radius:var(--radius-sm)
}
.sender-row strong{font-size:.9rem}
.sender-actions{display:flex;gap:8px}
.sender-actions button{min-block-size:33px;padding:4px 10px;font-size:.81rem}
.key-box{
  margin-block-start:10px;padding:12px;border-radius:var(--radius-sm);
  background:rgba(17,49,39,.45);border:1px solid rgba(110,231,183,.35);
  display:flex;flex-wrap:wrap;align-items:end;gap:10px
}
.key-box label{flex:1 1 260px}

/* Logs */
.log{
  padding:11px 13px;block-size:max(180px,48vh);block-size:max(180px,48dvh);
  color:#dce7f8;font:12px/1.6 ui-monospace,"SFMono-Regular",Consolas,monospace;
  white-space:pre-wrap;overflow-wrap:anywhere
}
.log .warn{color:var(--warning)}.log .error{color:var(--danger)}

/* Routing & Dialog */
.routing-card>summary{min-block-size:32px;font-weight:700;padding-block:4px}
.routing-card[open]>summary{margin-block-end:8px}
.routing-controls{display:grid;gap:14px;margin-block:12px}
.routing-trust{display:grid;grid-template-columns:minmax(0,460px) max-content;align-items:end;gap:10px}
.routing-trust button{justify-self:start}
.routing-trust input{font-family:ui-monospace,Consolas,monospace}
.routing-scope,.routing-targets{margin-block:6px}
.routing-form [aria-invalid=true]{border-color:var(--danger)}
.routing-history{max-block-size:max(180px,42vh);max-block-size:max(180px,42dvh)}
.routing-dialog{
  inline-size:min(92vw,440px);max-block-size:85vh;overflow:auto;
  border:1px solid var(--line-strong);border-radius:var(--radius);padding:20px;
  color:var(--text);background:var(--surface)
}
.routing-dialog:modal{overscroll-behavior:contain}
.routing-dialog::backdrop{background:rgba(5,9,14,.78)}
.routing-dialog h2{margin-block-end:8px}
.routing-dialog p{overflow-wrap:anywhere;color:var(--muted)}
.routing-dialog .section-actions{justify-content:flex-end;margin-block-start:16px}

.fold{margin-block-start:10px;border-block-start:1px solid var(--line);padding-block-start:10px}
.fold summary{font-size:.9rem;font-weight:650}

/* Test notification panel */
#testPanel{display:flex;flex-direction:column;min-block-size:0}
#testPanel .test-head{display:flex;flex-wrap:wrap;align-items:baseline;justify-content:space-between;gap:4px 12px;margin-block-end:10px;flex:none}
#testPanel .test-head h2{margin:0}
#testPanel .test-head .muted{margin:0;font-size:.82rem}
.test-form{display:grid;grid-template-columns:minmax(130px,1fr) minmax(150px,1.2fr) minmax(170px,1.3fr) minmax(105px,.75fr);grid-template-rows:auto minmax(0,1fr);gap:10px 12px;flex:1 1 auto;min-block-size:0;align-items:stretch}
.test-form label{min-inline-size:0}
.test-form .test-body{grid-column:1 / 4;display:flex;flex-direction:column;min-block-size:0}
.test-form .test-body textarea{flex:1 1 auto;min-block-size:56px;inline-size:100%;padding:7px 11px;border:1px solid var(--control);border-radius:var(--radius-sm);background:var(--field);color:var(--text);resize:vertical;line-height:1.45;transition:border-color .15s ease,box-shadow .15s ease}
.test-form .test-body textarea:focus{border-color:var(--accent);box-shadow:0 0 0 3px rgba(91,155,255,.18);outline:none}
.test-form .test-submit{grid-column:4;align-self:end;inline-size:100%;min-block-size:42px}
#testMsg{flex:none}

/* Desktop monitoring views use the available workspace, leaving controls in flow.
   Compact viewports keep the document scrollable and proportional list limits. */
@supports selector(:has(*)){
@media(min-width:961px) and (min-height:760px){
  .workspace:has(> .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]):not([hidden])){
    max-inline-size:none;display:flex;flex-direction:column;
    block-size:calc(100vh - var(--topbar-h));block-size:calc(100dvh - var(--topbar-h))
  }
  .workspace:has(> .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]):not([hidden]))>.console-status{
    flex:none
  }
  .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]){
    flex:1 1 auto;min-block-size:0
  }
  .view[data-view="overview"]{
    grid-template-rows:auto auto minmax(180px,1fr) minmax(clamp(206px,25vh,270px),auto);
    grid-template-rows:auto auto minmax(180px,1fr) minmax(clamp(206px,25dvh,270px),auto)
  }
  .view[data-view="overview"] .test-form .test-body textarea{resize:none;min-block-size:48px}
  .view[data-view="overview"]>.grid-2{align-items:stretch;min-block-size:0}
  .view[data-view="overview"]>.grid-2>.panel,
  .view[data-view="history"]>.panel,.view[data-view="logs"]>.panel{
    display:flex;flex-direction:column;min-block-size:0
  }
  .view[data-view="history"],.view[data-view="logs"]{grid-template-rows:auto minmax(240px,1fr)}
  .view[data-view="overview"]>.grid-2>.panel>:not(.table-scroll),
  .view[data-view="history"]>.panel>:not(.table-scroll),
  .view[data-view="logs"]>.panel>:not(.log){flex:none}
  #agents.table-scroll,#queue.table-scroll,#history.table-scroll{
    flex:1 1 0;min-block-size:0;max-block-size:none
  }
  #logView.log{flex:1 1 0;block-size:auto;min-block-size:140px}
  #audit.table-scroll{max-block-size:max(140px,40vh);max-block-size:max(140px,40dvh)}
}

@media(min-width:961px) and (min-height:760px) and (max-height:900px){
  .workspace:has(> .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]):not([hidden])){--workspace-pad:14px}
  .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]){gap:12px}
  .view:is([data-view="overview"],[data-view="history"],[data-view="logs"]) .panel{padding:12px 14px}
  .view[data-view="overview"] .metric-card{padding:10px 14px}
  .view:is([data-view="overview"],[data-view="history"]) .card-head{margin-block-end:6px}
  #testPanel .test-head{margin-block-end:6px}
  .view[data-view="overview"] .test-form{gap:8px 10px}
  #audit.table-scroll{max-block-size:max(140px,30vh);max-block-size:max(140px,30dvh)}
}
}
@media(max-width:960px){
  .console{grid-template-columns:minmax(0,1fr)}
  .sidebar{
    position:static;block-size:auto;flex-direction:row;overflow-x:auto;
    border-inline-end:0;border-block-end:1px solid var(--line);padding:8px 12px;gap:6px
  }
  .nav-group,.sidebar-foot{display:none}
  .nav-item{inline-size:auto;flex:none;padding:7px 12px}
  .metrics{grid-template-columns:repeat(2,minmax(0,1fr))}
  .grid-2,.grid-split{grid-template-columns:minmax(0,1fr)}
  .test-form{grid-template-columns:repeat(2,minmax(0,1fr));grid-template-rows:auto}
  .test-form .test-body,.test-form .test-submit{grid-column:1 / -1}
  .table-scroll,.log,.inbox-list{overscroll-behavior:auto}
}
@media(max-width:520px){
  .metrics{grid-template-columns:minmax(0,1fr)}
  .routing-trust{grid-template-columns:minmax(0,1fr)}
  .test-form{grid-template-columns:minmax(0,1fr)}
  .row button{inline-size:100%}
  .protocol{display:none}
}
@media(forced-colors:active){
  .topbar,.sidebar,.panel,.auth-panel,.table-scroll,.log,.metric-card{border-color:CanvasText}
  :focus-visible{outline-color:Highlight}
}
</style>
<script src="/admin/app.js" defer></script>
</head>
<body>
<header id="dashboardBar" class="topbar" hidden>
  <div class="topbar-inner">
    <div class="brand">
      <span class="glyph" aria-hidden="true"><svg viewBox="0 0 64 64" fill="none"><path d="M32 15.5c-6.9 0-12.5 5.6-12.5 12.5v7.8l-3.1 4.4a1.6 1.6 0 0 0 1.3 2.5h28.6a1.6 1.6 0 0 0 1.3-2.5l-3.1-4.4V28c0-6.9-5.6-12.5-12.5-12.5Z" fill="currentColor"/><path d="M27.2 45.2a4.9 4.9 0 0 0 9.6 0" stroke="currentColor" stroke-width="3.2" stroke-linecap="round"/></svg></span>
      <div>DeskPing<small>局域网桌面通知网关</small></div>
    </div>
    <div class="bar-actions">
      <span id="portBadges" class="pill live">API — · 管理 —</span>
      <span id="ver" class="protocol">HTTP / WS · 未加密</span>
      <button id="logout" class="secondary" type="button">退出登录</button>
    </div>
  </div>
</header>

<main>
  <div id="entry" class="auth-wrap">
    <div class="auth-panel">
      <p class="auth-brand">
        <span class="glyph" aria-hidden="true"><svg viewBox="0 0 64 64" fill="none"><path d="M32 15.5c-6.9 0-12.5 5.6-12.5 12.5v7.8l-3.1 4.4a1.6 1.6 0 0 0 1.3 2.5h28.6a1.6 1.6 0 0 0 1.3-2.5l-3.1-4.4V28c0-6.9-5.6-12.5-12.5-12.5Z" fill="currentColor"/><path d="M27.2 45.2a4.9 4.9 0 0 0 9.6 0" stroke="currentColor" stroke-width="3.2" stroke-linecap="round"/></svg></span>
        DeskPing 网关管理
      </p>
      <p id="plainHttpNotice">HTTP 未加密，登录密码和通知可能被监听，请确认当前处于可信局域网。</p>
      <section id="login">
        <h1>登录控制台</h1>
        <p class="muted">输入当前网关的管理员密码。</p>
        <form id="loginForm" class="auth-form" method="post" action="/api/v1/admin/login">
          <fieldset id="loginFields" disabled>
            <label for="key">管理员密码<input id="key" type="password" autocomplete="current-password" aria-describedby="loginHint" required maxlength="1024"></label>
            <button id="loginButton" type="submit">登录</button>
          </fieldset>
        </form>
        <p id="loginMsg" class="msg info" role="status" aria-live="polite">正在加载登录页。若一直未就绪，请刷新或使用现代浏览器。</p>
        <p id="loginHint" class="auth-foot">首次登录：打开网关数据目录中的 <code>管理员初始密码.txt</code>，复制冒号后的密码。</p>
      </section>
      <section id="changePw" hidden>
        <h1>设置新密码</h1>
        <p class="muted">继续之前必须修改初始密码。改密后网关将自动删除初始密码文件。</p>
        <form id="changeForm" class="auth-form" method="post" action="/api/v1/admin/change-password">
          <fieldset id="changeFields" disabled>
            <label for="newPw">新密码（至少 8 位）<input id="newPw" type="password" autocomplete="new-password" required minlength="8" maxlength="1024"></label>
            <label for="newPw2">确认新密码<input id="newPw2" type="password" autocomplete="new-password" required minlength="8" maxlength="1024"></label>
            <button id="changeButton" type="submit">保存并进入控制台</button>
          </fieldset>
        </form>
        <p id="changeMsg" class="msg info" role="status" aria-live="polite"></p>
        <button id="authLogout" class="secondary auth-exit" type="button">退出登录</button>
      </section>
    </div>
  </div>

  <div id="app" class="console" hidden>
    <nav class="sidebar" aria-label="控制台导航">
      <div class="nav-group">监控与投递</div>
      <button type="button" class="nav-item" data-nav="overview" aria-current="page"><span class="nav-dot"></span>总览监控</button>
      <button type="button" class="nav-item" data-nav="history"><span class="nav-dot"></span>投递记录</button>
      <div class="nav-group">接入与测试</div>
      <button type="button" class="nav-item" data-nav="api"><span class="nav-dot"></span>应用与 API 接入</button>
      <div class="nav-group">运维与配置</div>
      <button type="button" class="nav-item" data-nav="routing"><span class="nav-dot"></span>路由与发现</button>
      <button type="button" class="nav-item" data-nav="upgrade"><span class="nav-dot"></span>客户端升级</button>
      <button type="button" class="nav-item" data-nav="settings"><span class="nav-dot"></span>系统设置</button>
      <button type="button" class="nav-item" data-nav="logs"><span class="nav-dot"></span>运行与审计日志</button>
      <div class="sidebar-foot">API 与管理端口已分离，业务洪峰不会阻塞后台操作。</div>
    </nav>

    <div class="workspace">
      <p id="overviewMsg" class="msg console-status" role="status"></p>

      <!-- View 1: Overview -->
      <section class="view" data-view="overview">
        <div class="view-head">
          <div>
            <h1>总览监控</h1>
            <p>实时查看客户端在线状态、待投递队列并快速发送测试通知。</p>
          </div>
        </div>
        <div class="console-heading" id="appTitle" tabindex="-1" role="group" aria-label="网关状态摘要">
          <dl class="metrics">
            <div class="metric-card"><dt>在线客户端</dt><dd id="onlineNum">—</dd></div>
            <div class="metric-card"><dt>待投递通知</dt><dd id="queueNum">—</dd></div>
            <div class="metric-card"><dt>待收件账号</dt><dd id="userNum">—</dd></div>
            <div class="metric-card"><dt>端口隔离</dt><dd id="portSummary" class="port-val">加载中…</dd></div>
          </dl>
        </div>

        <div class="grid-2">
          <section class="panel" id="agentsCard">
            <div class="card-head"><h2 id="agentsTitle">在线客户端</h2></div>
            <div id="agents" class="table-scroll" tabindex="0" role="region" aria-labelledby="agentsTitle"></div>
          </section>
          <section class="panel">
            <div class="card-head"><h2 id="queueTitle">离线队列</h2></div>
            <div id="queue" class="table-scroll" tabindex="0" role="region" aria-labelledby="queueTitle"></div>
          </section>
        </div>

        <section class="panel" id="testPanel">
          <div class="test-head">
            <h2>发送测试通知</h2>
            <p class="muted">可向在线/离线 Windows 用户发送测试通知，或直接发给虚拟测试用户（默认 <code>test_user</code>）并在「应用与 API 接入」中查收。</p>
          </div>
          <form id="testForm" class="test-form">
            <label for="tUser">收件账号<input id="tUser" placeholder="test_user 或 Windows 用户名" required></label>
            <label for="tTitle">标题<input id="tTitle" value="DeskPing 测试通知" required maxlength="200"></label>
            <label for="tUrl">报告链接（可选）<input id="tUrl" type="url" placeholder="http(s)://…"></label>
            <label for="tLevel">级别<select id="tLevel"><option value="info">信息</option><option value="success" selected>成功</option><option value="warning">提醒</option><option value="error">错误</option></select></label>
            <label class="test-body" for="tBody">正文<textarea id="tBody" rows="2" maxlength="2000">看到通知说明推送链路正常</textarea></label>
            <button class="test-submit" type="submit">发送测试</button>
          </form>
          <p id="testMsg" class="msg" role="status"></p>
        </section>
      </section>

      <!-- View 2: Delivery History -->
      <section class="view" data-view="history" hidden>
        <div class="view-head">
          <div>
            <h1>投递记录</h1>
            <p>按收件账号与投递状态筛选最近 100 条推送记录。</p>
          </div>
        </div>
        <section class="panel" id="historyCard">
          <div class="card-head">
            <h2 id="historyTitle">最近投递</h2>
            <div class="refresh-tools">
              <small id="historyFreshness" class="freshness">尚未更新</small>
              <button id="historyRefresh" class="secondary" type="button" aria-label="刷新投递记录">刷新</button>
            </div>
          </div>
          <form id="historyForm" class="row">
            <label for="hUser">收件账号<input id="hUser" placeholder="留空查全部"></label>
            <label for="hStatus">状态<select id="hStatus"><option value="">全部</option><option value="delivered">已送达</option><option value="queued">排队中</option><option value="expired">已过期</option><option value="oversize">超出大小限制</option><option value="suppressed">已抑制</option></select></label>
            <button class="secondary" type="submit">查询</button>
          </form>
          <p id="historyMsg" class="msg" role="status"></p>
          <div id="history" class="table-scroll" tabindex="0" role="region" aria-labelledby="historyTitle"></div>
        </section>
      </section>

      <!-- View 3: Apps, API Guide & Virtual Test User -->
      <section class="view" data-view="api" hidden>
        <div class="view-head">
          <div>
            <h1>应用与 API 接入</h1>
            <p>管理外部调用密钥、查看 API 接口规范，并通过虚拟测试用户验证 API 可达性与内容展示。</p>
          </div>
        </div>

        <div class="grid-split">
          <div class="stack">
            <section class="panel">
              <h2>API 接入说明</h2>
              <p class="muted">外部系统仅需访问独立 API 端口；在右侧向测试账号发送消息即可验证连通性。</p>
              <div class="endpoint-grid">
                <div class="endpoint-item"><small>推送接口 (POST)</small><code id="apiNotifyUrl">http://127.0.0.1:3303/api/v1/notify</code></div>
                <div class="endpoint-item"><small>认证请求头 · 健康检查</small><code>X-API-Key: &lt;密钥&gt;</code><small style="margin-top:4px"><code id="apiHealthUrl">http://127.0.0.1:3303/healthz</code></small></div>
              </div>
              <details class="fold">
                <summary>请求字段说明（receiverUid、title、body、url、level、priority）</summary>
                <div class="table-scroll">
                  <table aria-label="API 请求字段说明">
                    <thead><tr><th>字段</th><th>类型</th><th>必填</th><th>说明</th></tr></thead>
                    <tbody>
                      <tr><td><code>items[].receiverUid</code></td><td>string</td><td>是</td><td>Windows 用户名（小写）或虚拟测试账号 <code>test_user</code></td></tr>
                      <tr><td><code>items[].title</code></td><td>string</td><td>是</td><td>通知标题（1–200 字符）</td></tr>
                      <tr><td><code>items[].body</code></td><td>string</td><td>否</td><td>通知正文（最多 2000 字符）</td></tr>
                      <tr><td><code>items[].url</code></td><td>string</td><td>否</td><td>HTTP(S) 报告链接</td></tr>
                      <tr><td><code>items[].level</code></td><td>enum</td><td>否</td><td><code>info</code> / <code>success</code> / <code>warning</code> / <code>error</code></td></tr>
                      <tr><td><code>items[].status</code></td><td>string</td><td>否</td><td>缺省 <code>level</code> 时的兜底映射（失败/异常→<code>error</code>、警告→<code>warning</code>、通过→<code>success</code>，其余含「成功」→<code>info</code>）</td></tr>
                      <tr><td><code>items[].priority</code></td><td>enum</td><td>否</td><td><code>normal</code> / <code>high</code> / <code>critical</code></td></tr>
                    </tbody>
                  </table>
                </div>
              </details>
              <div class="section-bar" style="margin-top:10px">
                <div class="code-tabs" role="group" aria-label="调用示例语言">
                  <button type="button" class="code-tab" data-lang="curl" aria-pressed="true">cURL</button>
                  <button type="button" class="code-tab" data-lang="powershell" aria-pressed="false">PowerShell</button>
                </div>
                <button id="copyApiExample" class="secondary" type="button">复制示例</button>
              </div>
              <pre id="apiExampleCode" class="code-block" tabindex="0"></pre>
              <p id="apiCopyMsg" class="msg" role="status"></p>
            </section>

            <section class="panel">
              <h2>应用密钥管理</h2>
              <p class="muted">每个发送方使用独立 <code>X-API-Key</code>，密钥仅在创建或重置时显示一次。</p>
              <form id="senderForm" method="post" class="row">
                <label for="senderId">应用标识<input id="senderId" placeholder="code-review-hub" pattern="[a-zA-Z0-9._\-]{1,64}" required maxlength="64"></label>
                <button type="submit">创建应用</button>
              </form>
              <p id="senderMsg" class="msg" role="status"></p>
              <div id="keyBox" class="key-box" hidden>
                <label>请立即复制密钥，仅显示一次<input id="senderKey" autocomplete="off" readonly></label>
                <button id="copySenderKey" type="button" class="secondary">复制密钥</button>
                <button id="hideKey" type="button" class="secondary">已复制，隐藏</button>
              </div>
              <div id="senders" class="sender-list"></div>
            </section>
          </div>

          <div class="stack">
            <section class="panel">
              <h2>虚拟测试用户与 API 可达性</h2>
              <p class="muted">外部系统调用 <code>/api/v1/notify</code> 向该虚拟账号发送通知时，网关会直接代收并在下方显示（即使开启“成功通知抑制”也会代收），无需安装 Windows 客户端即可验证连通性。</p>
              <form id="testUserForm" class="row">
                <label for="testUserInput">虚拟测试用户名<input id="testUserInput" value="test_user" placeholder="test_user" required maxlength="120"></label>
                <button type="submit">保存测试用户</button>
              </form>
              <p id="testUserMsg" class="msg" role="status"></p>

              <form id="apiProbeForm" class="row" style="margin-top:10px">
                <label class="grow" for="probeApiKey">本地一键探测 API（可选填 X-API-Key 发送真实请求）<input id="probeApiKey" type="password" autocomplete="off" placeholder="留空仅检测 /healthz"></label>
                <button type="submit" class="secondary">探测 API 可达性</button>
              </form>
              <p id="probeMsg" class="msg" role="status"></p>

              <div class="section-bar" style="margin-top:14px">
                <h2 id="testInboxTitle">虚拟测试收件箱</h2>
                <div class="section-actions">
                  <button id="testInboxRefresh" class="secondary" type="button">刷新</button>
                  <button id="testInboxClear" class="danger" type="button">清空</button>
                </div>
              </div>
              <p id="testInboxMsg" class="msg" role="status" aria-live="polite"></p>
              <div id="testInbox" class="inbox-list" tabindex="0" role="region" aria-labelledby="testInboxTitle"></div>
            </section>
          </div>
        </div>
      </section>

      <!-- View 4: Routing & Discovery -->
      <section class="view" data-view="routing" hidden>
        <div class="view-head">
          <div>
            <h1>路由与自动发现</h1>
            <p>配置同网段 UDP 自动发现、核对公开信任码，并向已登记客户端安全签发地址迁移。</p>
          </div>
        </div>
        <details class="panel routing-card" id="routingDetails" open>
          <summary id="routingTitle">自动发现、信任码与地址迁移</summary>
          <p id="routingState" class="muted">展开后读取受信路由状态。</p>
          <form id="discoveryForm" class="row" hidden method="post">
            <label class="check"><input id="discoverOn" type="checkbox">启用同网段自动发现</label>
            <label>UDP 端口<input id="discoverPort" type="number" min="1" max="65535" required></label>
            <label class="grow">网卡<select id="discoverHost"><option value="">自动匹配客户端子网</option></select></label>
            <button type="submit">保存并应用</button>
          </form>
          <p class="muted">更改 UDP 端口后，依赖自动发现的客户端需使用新信任码重新生成。跨网段请在配置器填写可解析的主机名或私网 IP，通过 TCP 直连。</p>
          <p id="discoverMsg" class="msg" role="status"></p>
          <div id="routingControls" class="routing-controls" hidden>
            <div>
              <div class="row routing-trust">
                <label for="routingTrust">公开信任码<input id="routingTrust" readonly spellcheck="false" aria-describedby="routingTrustHint"></label>
                <button id="routingCopy" class="secondary" type="button">复制信任码</button>
              </div>
              <p id="routingTrustHint" class="muted">首次登记请在网关本机启动控制台核对，或通过已验证渠道比对后再粘贴到配置工具。签名只验证路由身份；HTTP/WS 仍然不加密。</p>
              <p id="routingCopyMsg" class="msg" role="status"></p>
            </div>
            <div>
              <h2 id="routingFormTitle">下发网关地址</h2>
              <p class="muted">先为一台电脑验证通知与回执，再全量下发。目标验签或注册失败时客户端保留原地址。</p>
              <form id="routingForm" class="routing-form" action="/api/v1/admin/routing/preflight" method="post" aria-labelledby="routingFormTitle">
                <div class="row">
                  <label for="routingHost">目标 IPv4 地址<input id="routingHost" name="host" placeholder="192.168.1.20" inputmode="decimal" maxlength="15" autocomplete="off" required></label>
                  <label for="routingPort">目标 API 端口<input id="routingPort" name="port" type="number" min="1" max="65535" value="3303" required></label>
                </div>
                <fieldset class="routing-scope">
                  <legend>范围</legend>
                  <div class="row">
                    <label class="check"><input name="scope" type="radio" value="pilot" checked>指定用户或设备</label>
                    <label class="check"><input name="scope" type="radio" value="all">全部已登记客户端</label>
                  </div>
                </fieldset>
                <div class="row routing-targets" id="routingTargets">
                  <label for="routingUid">Windows 用户名<input id="routingUid" aria-describedby="routingScopeHint" name="targetUid" maxlength="120" autocomplete="off" spellcheck="false"></label>
                  <label for="routingMachine">Windows 机器名<input id="routingMachine" aria-describedby="routingScopeHint" name="targetMachine" maxlength="120" autocomplete="off" spellcheck="false"></label>
                </div>
                <p class="muted" id="routingScopeHint">至少填一个条件；都填写时须同时匹配。</p>
                <button id="routingPreflight" type="submit">验证目标并继续</button>
              </form>
              <p id="routingMsg" class="msg" role="status"></p>
            </div>
            <div>
              <div class="section-bar">
                <h2 id="routingReportsTitle">迁移反馈</h2>
                <div class="section-actions"><button id="routingRefresh" class="secondary" type="button">刷新迁移状态</button></div>
              </div>
              <p id="routingLatest" class="muted"></p>
              <div id="routingReports" class="table-scroll routing-history" tabindex="0" role="region" aria-labelledby="routingReportsTitle"></div>
            </div>
          </div>
          <dialog id="routingConfirm" class="routing-dialog" aria-labelledby="routingConfirmTitle">
            <h2 id="routingConfirmTitle">确认签发地址迁移</h2>
            <p id="routingConfirmText"></p>
            <form method="dialog" class="section-actions">
              <button value="cancel" type="submit" class="secondary" autofocus>取消</button>
              <button value="confirm" type="submit">签发并下发</button>
            </form>
          </dialog>
        </details>
      </section>

      <!-- View 5: Client Upgrade -->
      <section class="view" data-view="upgrade" hidden>
        <div class="view-head">
          <div>
            <h1>客户端自动升级</h1>
            <p>上传通用版 <code>DeskPingNative.exe</code>，向已登记信任码的 Windows 客户端（如配对生成的 <code>DeskPing.exe</code>）静默下发并原地替换重启。</p>
          </div>
        </div>
        <p id="upgradeState" class="muted">正在读取升级状态…</p>

        <div class="grid-2">
          <section class="panel">
            <h2 id="upgradeUploadTitle">上传客户端安装包</h2>
            <p class="muted">请上传新版本未配对的通用模板 <code>DeskPingNative.exe</code>（x64 或 x86）。服务端会自动校验 PE 架构与空白 v3 配置槽，支持同版本覆盖重推，禁止低版本回退；客户端静默升级时会自动迁移自身连接配置与信任码并原地替换（保持 <code>DeskPing.exe</code> 文件名与开机自启不变）。</p>
            <form id="upgradeUploadForm" class="stack" method="post">
              <div class="row">
                <label for="upgradeVersion">版本号<input id="upgradeVersion" placeholder="0.1.0-preview.11" required maxlength="64"></label>
                <label class="grow" for="upgradeFile">通用版 EXE 文件<input id="upgradeFile" type="file" accept=".exe" required></label>
              </div>
              <div>
                <button id="upgradeUploadBtn" type="submit">上传并校验安装包</button>
              </div>
            </form>
            <p id="upgradeUploadMsg" class="msg" role="status"></p>
            <div class="section-bar" style="margin-top:12px">
              <h2 id="upgradePackagesTitle">已上传安装包</h2>
            </div>
            <div id="upgradePackages" class="table-scroll" tabindex="0" role="region" aria-labelledby="upgradePackagesTitle"></div>
          </section>

          <section class="panel" id="upgradeControls">
            <h2 id="upgradePublishTitle">签发静默升级并重启</h2>
            <p class="muted">仅对已配置信任码（<code>DP1</code>）的客户端生效；客户端使用网关 Ed25519 私钥签名与 SHA-256 双重校验后静默替换并重启。建议先灰度单台设备验证。</p>
            <form id="upgradePublishForm" class="routing-form" method="post" aria-labelledby="upgradePublishTitle">
              <div class="row">
                <label class="grow" for="upgradeTargetVersion">目标版本<select id="upgradeTargetVersion" required><option value="">请先上传客户端安装包</option></select></label>
              </div>
              <fieldset class="routing-scope">
                <legend>下发范围</legend>
                <div class="row">
                  <label class="check"><input name="upgradeScope" type="radio" value="pilot" checked>指定用户或设备（推荐先灰度）</label>
                  <label class="check"><input name="upgradeScope" type="radio" value="all">全部已登记客户端</label>
                </div>
              </fieldset>
              <div class="row routing-targets" id="upgradeTargets">
                <label for="upgradeUid">Windows 用户名<input id="upgradeUid" name="upgradeUid" aria-describedby="upgradeScopeHint" maxlength="120" autocomplete="off" spellcheck="false"></label>
                <label for="upgradeMachine">Windows 机器名<input id="upgradeMachine" name="upgradeMachine" aria-describedby="upgradeScopeHint" maxlength="120" autocomplete="off" spellcheck="false"></label>
              </div>
              <p class="muted" id="upgradeScopeHint">至少填一个条件；都填写时须同时匹配。</p>
              <div class="section-actions">
                <button id="upgradePublishBtn" type="submit">下发静默升级</button>
                <button id="upgradeCancelBtn" type="button" class="secondary">撤销待执行计划</button>
              </div>
            </form>
            <p id="upgradePublishMsg" class="msg" role="status"></p>
          </section>
        </div>

        <section class="panel">
          <div class="section-bar">
            <h2 id="upgradeReportsTitle">升级计划与执行反馈</h2>
            <div class="section-actions">
              <small id="upgradeFreshness" class="freshness">尚未更新</small>
              <button id="upgradeRefresh" class="secondary" type="button">刷新状态</button>
            </div>
          </div>
          <p id="upgradeActive" class="muted">目前没有生效中的自动升级计划。</p>
          <div id="upgradeReports" class="table-scroll routing-history" tabindex="0" role="region" aria-labelledby="upgradeReportsTitle"></div>
        </section>

        <dialog id="upgradeConfirm" class="routing-dialog" aria-labelledby="upgradeConfirmTitle">
          <h2 id="upgradeConfirmTitle">确认下发静默升级</h2>
          <p id="upgradeConfirmText"></p>
          <form method="dialog" class="section-actions">
            <button value="cancel" type="submit" class="secondary" autofocus>取消</button>
            <button value="confirm" type="submit">确认签发并重启客户端</button>
          </form>
        </dialog>
      </section>

      <!-- View 6: Settings -->
      <section class="view" data-view="settings" hidden>
        <div class="view-head">
          <div>
            <h1>系统设置</h1>
            <p>配置日志与推送记录保留天数、队列上限、心跳与端口监听说明。</p>
          </div>
        </div>
        <section class="panel">
          <h2>网络与端口分离</h2>
          <p class="muted" id="networkInfo">读取中…</p>
          <p class="muted">可在 <code>config.json</code> 中设置 <code>port</code>（API/WS，默认 <code>3303</code>）和 <code>adminPort</code>（Web 管理，默认 <code>3304</code>），或使用环境变量 <code>DESKPING_PORT</code> / <code>DESKPING_ADMIN_PORT</code>（重启生效）。</p>
        </section>
        <section class="panel">
          <h2>通知与数据保留策略</h2>
          <p class="muted">日志和推送记录填 0 表示永久保留；审计至少保留 1 天。保存后会立即清理过期记录。</p>
          <form id="settingsForm" class="row">
            <label for="logDays">日志保留天数<input id="logDays" type="number" min="0" required></label>
            <label for="histDays">推送记录保留天数<input id="histDays" type="number" min="0" required></label>
            <label for="auditDays">审计保留天数<input id="auditDays" type="number" min="1" max="36500" required></label>
            <label for="ttlDays">新通知有效天数<input id="ttlDays" type="number" min="1" max="36500" required></label>
            <label for="queueLimit">每人队列上限<input id="queueLimit" type="number" min="1" max="100000" required></label>
            <label for="heartbeat">心跳秒数（重启生效）<input id="heartbeat" type="number" min="1" max="86400" required></label>
            <label class="check" for="suppressSuccess"><input id="suppressSuccess" type="checkbox">无缺陷成功通知不弹窗</label>
            <button id="settingsSave" type="submit" disabled>保存并立即清理</button>
          </form>
          <p id="setMsg" class="msg" role="status"></p>
        </section>
        <section class="panel">
          <h2>客户端默认偏好下发</h2>
          <p class="muted">统一配置 Windows 客户端的默认浮窗时长、本地历史保留天数、系统通知开关与提示音。保存后立即推送给在线客户端，离线客户端上线时自动同步。</p>
          <form id="clientPolicyForm" class="row">
            <label for="clientDurationSec">默认浮窗时长（3–60 秒）<input id="clientDurationSec" type="number" min="3" max="60" value="60" required></label>
            <label for="clientHistoryDays">客户端记录保留（1–3650 天）<input id="clientHistoryDays" type="number" min="1" max="3650" value="365" required></label>
            <label class="check" for="clientSystemNotify"><input id="clientSystemNotify" type="checkbox" checked>同步未读到 Windows 通知中心（新版静默，旧版系统横幅）</label>
            <label class="check" for="clientSound"><input id="clientSound" type="checkbox">默认开启提示音</label>
            <label class="check" for="clientPolicyForce"><input id="clientPolicyForce" type="checkbox">强制覆盖已自定义本地设置的客户端</label>
            <button id="clientPolicySave" type="submit" disabled>保存并下发客户端</button>
          </form>
          <p id="clientPolicyMsg" class="msg" role="status"></p>
        </section>
      </section>

      <!-- View 6: Logs & Audit -->
      <section class="view" data-view="logs" hidden>
        <div class="view-head">
          <div>
            <h1>运行与审计日志</h1>
            <p>实时流式查看网关运行日志与安全审计记录。</p>
          </div>
        </div>
        <section class="panel">
          <div class="section-bar">
            <h2 id="logTitle">实时运行日志</h2>
            <div class="section-actions">
              <small id="logState">连接中</small><button id="logPauseBtn" class="secondary" type="button">暂停滚动</button>
            </div>
          </div>
          <pre id="logView" class="log" tabindex="0" role="region" aria-labelledby="logTitle"></pre>
          <details id="auditDetails" class="fold" open>
            <summary id="auditTitle">审计日志（最近 50 条）</summary>
            <div id="audit" class="table-scroll" tabindex="0" role="region" aria-labelledby="auditTitle"></div>
          </details>
        </section>
      </section>
    </div>
  </div>
</main>
</body>
</html>`;