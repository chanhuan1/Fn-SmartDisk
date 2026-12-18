<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from "vue";
import {
  api, fmtBytes, fmtAgo, fmtClock, sortDisks,
  type Overview, type Summary, type PowerEvent,
} from "../api";
import PowerConfirm from "../components/PowerConfirm.vue";
import PowerBadge from "../components/PowerBadge.vue";
import DiskTypeIcon from "../components/DiskTypeIcon.vue";
import SkeletonCards from "../components/SkeletonCards.vue";
import {
  IconWarn, IconPowerOff, IconWake, IconLog, IconRefresh,
} from "../icons";

const emit = defineEmits<{ (e: "open", id: string): void }>();

const data = ref<Overview | null>(null);
const loading = ref(true);
const refreshing = ref(false);
const fetchError = ref<string | null>(null);
const toast = ref<{ ok: boolean; warn?: boolean; msg: string } | null>(null);
const events = ref<PowerEvent[]>([]);
const showLog = ref(true);
const clearingLog = ref(false);
const confirmClearLog = ref(false);
const now = ref(Math.floor(Date.now() / 1000));
let ageTimer = 0;
let toastTimer = 0;
let clearConfirmTimer = 0;

function resetClearConfirm() {
  confirmClearLog.value = false;
  if (clearConfirmTimer) {
    window.clearTimeout(clearConfirmTimer);
    clearConfirmTimer = 0;
  }
}

function showToast(ok: boolean, msg: string, ms = 5000, warn = false) {
  toast.value = { ok, warn, msg };
  if (toastTimer) window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => (toast.value = null), ms);
}

async function load(isRefresh = false) {
  const hasData = data.value !== null;
  if (isRefresh && (refreshing.value || loading.value)) return;
  if (isRefresh || hasData) refreshing.value = true;
  else loading.value = true;
  fetchError.value = null;
  try {
    const [ov, lg] = await Promise.all([
      isRefresh ? api.refresh() : api.overview(),
      api.powerLog(100).catch(() => ({ events: [], count: 0 })),
    ]);
    data.value = ov;
    events.value = lg.events ?? [];
    if (!events.value.length) resetClearConfirm();
  } catch (e: any) {
    const msg = e?.message || "无法连接后端服务";
    if (hasData) showToast(false, msg, 5000);
    else fetchError.value = msg;
  } finally {
    loading.value = false;
    refreshing.value = false;
  }
}
onMounted(() => {
  void load();
  ageTimer = window.setInterval(() => (now.value = Math.floor(Date.now() / 1000)), 60_000);
});
onUnmounted(() => {
  window.clearInterval(ageTimer);
  if (toastTimer) window.clearTimeout(toastTimer);
  if (clearConfirmTimer) window.clearTimeout(clearConfirmTimer);
});

const disks = computed<Summary[]>(() => sortDisks(data.value?.disks ?? []));

// Modal state.
const modal = ref<{ disk: Summary; action: "offline" | "wake" } | null>(null);
function ask(d: Summary, action: "offline" | "wake") {
  modal.value = { disk: d, action };
}
async function onDone(ok: boolean, message: string, warn = false) {
  // Keep the modal open on failure so the user sees the error; close on ok.
  if (ok) {
    modal.value = null;
    showToast(ok, message, 5000, warn);
    await load(); // power operation already patched the cached overview
  }
}

// Sub-line under the power badge: offline duration / last-offline time.
function stateSub(d: Summary): string {
  if (d.hibernated && d.offlineAt) return `下线于 ${fmtClock(d.offlineAt)}（${fmtAgo(d.offlineAt, now.value)}）`;
  return "";
}

const actionMeta: Record<string, { text: string; cls: string }> = {
  sleep: { text: "休眠", cls: "sleep" },
  offline: { text: "下线", cls: "off" },
  wake: { text: "唤醒", cls: "on" },
  remount: { text: "补挂载", cls: "idle" },
  step: { text: "步骤", cls: "step" },
};
function evAction(a: string) {
  return actionMeta[a] ?? { text: a, cls: "unk" };
}

// Power-log status badge: ok → 成功, warn → 提示, failure → 失败.
// Legacy wake rows written before the warn flag existed (ok=false but the detail
// proves the disk came online) are shown as 提示 rather than 失败.
function evStatus(e: PowerEvent): "ok" | "warn" | "fail" {
  if (e.warn) return "warn";
  if (!e.ok && e.action === "wake" && (e.detail || "").includes("已唤醒上线")) return "warn";
  return e.ok ? "ok" : "fail";
}
function evStatusText(e: PowerEvent): string {
  const s = evStatus(e);
  return s === "ok" ? "成功" : s === "warn" ? "提示" : "失败";
}

async function clearLog() {
  if (clearingLog.value || !events.value.length) return;
  if (!confirmClearLog.value) {
    confirmClearLog.value = true;
    if (clearConfirmTimer) window.clearTimeout(clearConfirmTimer);
    clearConfirmTimer = window.setTimeout(() => {
      confirmClearLog.value = false;
      clearConfirmTimer = 0;
    }, 3500);
    return;
  }
  resetClearConfirm();
  clearingLog.value = true;
  try {
    await api.clearPowerLog();
    events.value = [];
    showToast(true, "操作日志已清空", 4000);
  } catch (e: any) {
    showToast(false, e?.message || "清空失败", 5000);
  } finally {
    clearingLog.value = false;
  }
}
</script>

<template>
  <div>
    <div class="pw-banner">
      <span class="pw-bico"><IconWarn :size="15" /></span>
      <div class="pw-btext">
        <strong>深度下线</strong>会把硬盘在内核层隔离（卸载卷 + 停转 + device offline），
        之后飞牛后台与文件管理器都无法唤醒它，只能在此手动唤醒。适合冷备盘。<br>
        <span class="pw-note2">注意：<strong>固态硬盘（SSD / NVMe）不能休眠</strong>，无机械结构无需停转；<strong>仅 SATA 机械硬盘（HDD）</strong>可进行深度下线/休眠。</span>
      </div>
      <button
        class="btn sm pw-refresh"
        :disabled="refreshing || loading"
        title="无唤醒刷新磁盘电源状态与操作日志"
        @click="load(true)"
      >
        <IconRefresh :size="14" :class="{ spin: refreshing }" /> {{ refreshing ? "刷新中" : "刷新状态" }}
      </button>
    </div>

    <div v-if="toast" class="pw-toast" :class="toast.warn ? 'warn' : (toast.ok ? 'ok' : 'err')" role="status">{{ toast.msg }}</div>

    <SkeletonCards v-if="loading" kind="power" />

    <div v-else-if="fetchError" class="state-box">
      <div class="icon"><IconWarn :size="36" /></div>
      <h3>无法加载</h3>
      <p>{{ fetchError }}</p>
      <button class="btn primary" @click="load()">重试</button>
    </div>

    <div v-else-if="data?.error" class="state-box">
      <div class="icon"><IconWarn :size="36" /></div>
      <h3>采集失败</h3>
      <p>{{ data.error }}</p>
      <button class="btn primary" @click="load(true)">重试</button>
    </div>

    <template v-else>
      <div class="pw-table">
        <div class="pw-row pw-head">
          <div class="c-disk">硬盘</div>
          <div class="c-vol">卷</div>
          <div class="c-cap">容量</div>
          <div class="c-state">电源状态</div>
          <div class="c-ops">操作</div>
        </div>
        <div v-if="!disks.length" class="pw-empty">未发现磁盘</div>
        <div v-for="d in disks" :key="d.id" class="pw-row" :class="{ off: d.hibernated }">
          <div
            class="c-disk clickable"
            tabindex="0"
            role="button"
            :title="`查看 ${d.model || d.name} 详情`"
            @click="emit('open', d.id)"
            @keydown.enter="emit('open', d.id)"
            @keydown.space.prevent="emit('open', d.id)"
          >
            <span class="pw-ico"><DiskTypeIcon :type="d.type" :size="17" /></span>
            <div class="pw-disk-info">
              <div class="pw-model">{{ d.model || "未知型号" }}</div>
              <div v-if="d.userNote" class="pw-note-tag" :title="d.userNote">
                <span class="tag note">{{ d.userNote }}</span>
              </div>
              <div class="pw-ser">{{ d.name }} · {{ d.serial || "—" }}</div>
              <div class="pw-mobile-meta">
                <span v-if="(d.volumePaths || []).length" class="pw-mvol">{{ (d.volumePaths || []).join(", ") }}</span>
                <span v-else class="pw-mnone">未挂载卷</span>
                <span class="pw-msep">·</span>
                <span class="pw-mcap">{{ fmtBytes(d.capacity) }}</span>
              </div>
            </div>
          </div>
          <div class="c-vol">
            <span
              v-if="(d.volumePaths || []).length"
              class="pw-vol"
              :title="(d.volumePaths || []).join(', ')"
            >{{ (d.volumePaths || []).join(", ") }}</span>
            <span v-else class="pw-none">—</span>
          </div>
          <div class="c-cap">{{ fmtBytes(d.capacity) }}</div>
          <div class="c-state">
            <PowerBadge :power-state="d.powerState" :hibernated="d.hibernated" />
            <span v-if="stateSub(d)" class="pw-sub">{{ stateSub(d) }}</span>
          </div>
          <div class="c-ops">
            <template v-if="!d.hibernated">
              <button
                class="btn sm danger" :disabled="!d.canOffline"
                :title="d.canOffline ? '卸载卷 → 停转 → device offline，飞牛无法唤醒' : d.noOfflineReason"
                @click="ask(d, 'offline')"
              ><IconPowerOff :size="13" /> 深度下线</button>
              <span v-if="!d.canOffline && d.noOfflineReason" class="pw-disabled-reason">{{ d.noOfflineReason }}</span>
            </template>
            <button v-else class="btn sm mint" title="恢复 running 并重扫总线，独立分区按 UUID 补挂载" @click="ask(d, 'wake')">
              <IconWake :size="13" /> 唤醒
            </button>
          </div>
        </div>
      </div>

      <!-- event log -->
      <div class="pw-log">
        <div class="pw-loghead">
          <button type="button" class="pw-logtoggle" :aria-expanded="showLog" @click="showLog = !showLog">
            <IconLog :size="14" />
            <span>操作日志</span>
            <span class="cnt" v-if="events.length">{{ events.length }}</span>
          </button>
          <div class="log-tools">
            <button
              type="button"
              class="log-clear"
              :class="{ armed: confirmClearLog }"
              :title="confirmClearLog ? '再次点击以永久清空全部操作日志' : '清空全部操作日志'"
              :disabled="clearingLog || !events.length"
              @click="clearLog"
            >{{ clearingLog ? "清空中…" : (confirmClearLog ? "确认清空？" : "清空") }}</button>
            <button type="button" class="caret-btn" :aria-label="showLog ? '收起日志' : '展开日志'" @click="showLog = !showLog">
              <span class="caret" :class="{ open: showLog }">▾</span>
            </button>
          </div>
        </div>
        <div v-if="showLog" class="pw-logbody">
          <div v-if="!events.length" class="pw-logempty">暂无操作记录</div>
          <div v-for="(e, i) in events" :key="i" class="pw-logrow">
            <span class="lt">{{ fmtClock(e.time) }}</span>
            <span class="la" :class="evAction(e.action).cls">{{ evAction(e.action).text }}</span>
            <span class="ld">
              <b>{{ e.diskId }}</b>
              <span v-if="e.model" class="lm"> {{ e.model }}</span>
            </span>
            <span class="ls" :class="evStatus(e)">{{ evStatusText(e) }}</span>
            <span class="lx">{{ e.detail || "—" }}</span>
          </div>
        </div>
      </div>
    </template>

    <PowerConfirm
      v-if="modal"
      :disk="modal.disk"
      :action="modal.action"
      @close="modal = null"
      @done="onDone"
    />
  </div>
</template>

<style scoped>
.pw-banner {
  display: flex; gap: 10px; align-items: flex-start; flex-wrap: wrap;
  background: rgba(232,168,62,.08); border: 1px solid rgba(232,168,62,.28);
  color: var(--ink-2); font-size: 12.5px; line-height: 1.6;
  border-radius: 10px; padding: 12px 14px; margin-bottom: 16px;
}
.pw-btext { flex: 1; min-width: 220px; }
.pw-refresh { flex: none; align-self: center; }
.pw-bico { color: var(--warn); flex: none; margin-top: 2px; display: inline-grid; place-items: center; }
.pw-bico :deep(svg) { width: 15px !important; height: 15px !important; }
.pw-banner strong { color: var(--warn); }
.pw-note2 { color: var(--ink-3); font-size: 12px; }
.pw-note2 strong { color: var(--acc); }
.pw-toast {
  position: sticky; top: 56px; z-index: 40; margin-bottom: 14px;
  padding: 11px 14px; border-radius: 9px; font-size: 13px; font-weight: 600;
  box-shadow: var(--shadow-2); backdrop-filter: blur(8px);
}
.pw-toast.ok { background: rgba(18, 42, 29, .92); border: 1px solid rgba(67,201,117,.45); color: var(--good); }
.pw-toast.err { background: rgba(48, 20, 22, .92); border: 1px solid rgba(236,91,82,.45); color: var(--crit); }
.pw-toast.warn { background: rgba(44, 34, 16, .92); border: 1px solid rgba(232,168,62,.45); color: var(--warn); }

.pw-table { background: linear-gradient(180deg, var(--panel-2), var(--panel)); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.pw-empty { padding: 28px; text-align: center; color: var(--ink-3); font-size: 13px; }
.pw-row {
  display: grid; grid-template-columns: minmax(0,2fr) minmax(0,1fr) 88px minmax(118px,1.15fr) minmax(0,1.55fr);
  gap: 12px; align-items: center; padding: 13px 16px; border-top: 1px solid var(--line-soft);
}
.pw-row.pw-head { border-top: none; background: var(--panel-3); font-size: 11px; font-weight: 700; letter-spacing: .6px; color: var(--ink-3); text-transform: uppercase; padding: 9px 16px; }
.pw-row.off .c-disk,
.pw-row.off .c-vol,
.pw-row.off .c-cap { opacity: .65; transition: opacity .15s; }
.pw-row.off .c-disk:hover { opacity: .95; }
.c-disk { display: flex; align-items: center; gap: 10px; min-width: 0; }
.c-disk.clickable {
  cursor: pointer; border-radius: 8px; padding: 4px 6px; margin: -4px -6px;
  transition: background .15s, opacity .15s;
}
.c-disk.clickable:hover { background: rgba(63,193,212,.06); }
.c-disk.clickable:hover .pw-model { color: var(--acc); }
.c-disk.clickable:focus-visible { outline: 2px solid var(--acc); outline-offset: 2px; }
.pw-disk-info { min-width: 0; flex: 1; }
.pw-ico { width: 32px; height: 32px; border-radius: 8px; flex: none; display: grid; place-items: center; background: var(--panel-3); border: 1px solid var(--line); color: var(--acc); }
.pw-model { font-weight: 700; color: var(--ink); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; transition: color .15s; }
.pw-note-tag { margin: 3px 0 1px; }
.pw-note-tag .tag.note { font-size: 10.5px; padding: 2px 7px; line-height: 1.4; white-space: normal; }
.pw-ser { font-family: var(--font-mono); font-size: 11.5px; color: var(--ink-3); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.pw-mobile-meta {
  display: none; flex-wrap: wrap; align-items: center; gap: 5px;
  margin-top: 3px; font-family: var(--font-mono); font-size: 11.5px;
}
.pw-mvol { color: var(--fair); font-weight: 700; }
.pw-mnone { color: var(--ink-3); }
.pw-msep { color: var(--ink-3); }
.pw-mcap { color: var(--ink-2); }
.c-vol { min-width: 0; }
.c-vol .pw-vol {
  display: block; font-family: var(--font-mono); font-size: 12.5px; font-weight: 700; color: var(--fair);
  white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
}
.pw-none { color: var(--ink-3); }
.c-cap { font-family: var(--font-mono); font-size: 12.5px; color: var(--ink-2); font-variant-numeric: tabular-nums; white-space: nowrap; }
.c-state { display: flex; flex-direction: column; gap: 4px; align-items: flex-start; min-width: 0; }
.pw-sub { font-size: 11px; color: var(--ink-3); font-family: var(--font-mono); }

/* event log */
.pw-log { margin-top: 18px; background: linear-gradient(180deg, var(--panel-2), var(--panel)); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.pw-loghead {
  width: 100%; display: flex; align-items: center; gap: 8px;
  background: var(--panel-3);
  padding: 6px 12px 6px 10px;
}
.pw-logtoggle {
  flex: 1; display: inline-flex; align-items: center; gap: 8px;
  background: none; border: none; cursor: pointer; text-align: left;
  padding: 5px 6px; color: var(--ink-2); font-size: 13px; font-weight: 700; font-family: var(--font-sans);
}
.pw-logtoggle:hover { color: var(--ink); }
.pw-logtoggle svg { color: var(--acc); width: 14px !important; height: 14px !important; flex: none; }
.pw-logtoggle .cnt { background: var(--acc-deep); color: var(--acc); font-size: 11px; font-weight: 700; padding: 1px 8px; border-radius: 999px; }
.log-tools { margin-left: auto; display: flex; align-items: center; gap: 8px; }
.log-clear {
  background: transparent; border: 1px solid var(--line); border-radius: 6px;
  color: var(--ink-3); font-size: 11.5px; font-weight: 600; padding: 3px 10px;
  font-family: var(--font-sans); cursor: pointer; transition: color .15s, border-color .15s, background .15s;
}
.log-clear:hover:not(:disabled) { color: var(--crit); border-color: rgba(236,91,82,.45); background: rgba(236,91,82,.08); }
.log-clear.armed:not(:disabled) { color: var(--crit); border-color: var(--crit); background: rgba(236,91,82,.18); font-weight: 700; }
.log-clear:disabled { opacity: .45; cursor: not-allowed; }
.caret-btn {
  background: none; border: none; cursor: pointer; padding: 4px 6px;
  display: inline-grid; place-items: center; color: var(--ink-3);
}
.caret-btn:hover { color: var(--ink); }
.caret { display: inline-block; color: inherit; transition: transform .18s; }
.caret.open { transform: rotate(180deg); }
.pw-logbody { max-height: 340px; overflow-y: auto; }
.pw-logempty { padding: 22px; text-align: center; color: var(--ink-3); font-size: 12.5px; }
.pw-logrow {
  display: grid; grid-template-columns: 88px 60px minmax(0,1.3fr) 50px minmax(0,2fr);
  gap: 8px; align-items: start; padding: 8px 16px; border-top: 1px solid var(--line-soft);
  font-size: 12.5px; min-width: 0;
}
.pw-logrow > span { min-width: 0; }
.pw-logrow .lt { font-family: var(--font-mono); color: var(--ink-3); font-size: 11.5px; }
.pw-logrow .la { font-weight: 700; font-size: 11.5px; text-align: center; padding: 2px 0; border-radius: 5px; border: 1px solid; }
.pw-logrow .la.sleep { color: var(--acc); border-color: rgba(63,193,212,.35); background: rgba(63,193,212,.1); }
.pw-logrow .la.off { color: var(--ink-3); border-color: var(--line); background: var(--panel-3); }
.pw-logrow .la.on { color: var(--good); border-color: rgba(67,201,117,.35); background: rgba(67,201,117,.1); }
.pw-logrow .la.idle { color: var(--fair); border-color: rgba(147,204,82,.32); background: rgba(147,204,82,.08); }
.pw-logrow .la.step { color: var(--ink-3); border-color: var(--line); background: transparent; border-style: dashed; }
.pw-logrow .la.unk { color: var(--unknown); border-color: var(--line); background: var(--panel-3); }
.pw-logrow .ld { overflow-wrap: anywhere; }
.pw-logrow .ld b { color: var(--ink); font-family: var(--font-mono); font-weight: 700; }
.pw-logrow .lm { color: var(--ink-3); font-size: 11.5px; }
.pw-logrow .ls { font-weight: 700; font-size: 11.5px; }
.pw-logrow .ls.ok { color: var(--good); }
.pw-logrow .ls.warn { color: var(--warn); }
.pw-logrow .ls.fail { color: var(--crit); }
.pw-logrow .lx { color: var(--ink-2); font-size: 12px; white-space: normal; word-break: break-all; overflow-wrap: anywhere; }
@media (max-width: 860px) {
  .pw-logrow { grid-template-columns: 78px 54px minmax(0,1fr) 46px; }
  .pw-logrow .lx {
    grid-column: 1 / -1;
    padding-top: 2px;
    font-size: 11.5px;
    color: var(--ink-3);
  }
}
.c-ops { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; min-width: 0; }
.pw-disabled-reason {
  font-size: 11px; line-height: 1.4; color: var(--ink-3);
  overflow-wrap: anywhere; word-break: break-word;
}
@media (max-width: 860px) {
  .pw-row { grid-template-columns: minmax(0,1.5fr) minmax(88px, auto) minmax(112px, 148px); }
  .c-vol, .c-cap { display: none; }
  .pw-row.pw-head .c-vol, .pw-row.pw-head .c-cap { display: none; }
  .pw-mobile-meta { display: flex; }
}
@media (max-width: 560px) {
  .pw-row.pw-head { display: none; }
  .pw-row { grid-template-columns: minmax(96px, auto) minmax(0, 1fr); gap: 10px 12px; padding: 13px 14px; }
  .pw-row .c-disk { grid-column: 1 / -1; }
  .pw-row .c-ops { align-items: flex-end; text-align: right; }
  .pw-logrow { padding: 8px 12px; }
}
</style>

