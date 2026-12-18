<script setup lang="ts">
import { ref, onMounted, onUnmounted } from "vue";
import { api } from "./api";
import Overview from "./views/Overview.vue";
import Detail from "./views/Detail.vue";
import Power from "./views/Power.vue";
import { IconDisk } from "./icons";

// Live app version from the backend (/api/health), shown in the tab bar.
const version = ref("");
onMounted(async () => {
  try {
    const h = await api.health();
    if (h.version) version.value = h.version;
  } catch {
    /* 版本号拿不到就不显示，不影响主功能 */
  }
});

// Hash-based mini router: "#/disk/<id>" detail, "#/power" power control,
// otherwise overview.
const route = ref<string>(location.hash || "#/");

function onHash() {
  route.value = location.hash || "#/";
  window.scrollTo(0, 0);
}

function go(id: string) {
  location.hash = `#/disk/${encodeURIComponent(id)}`;
}
function goHome() {
  location.hash = "#/";
}
function goPower() {
  location.hash = "#/power";
}

function diskId(): string | null {
  const m = route.value.match(/^#\/disk\/(.+)$/);
  if (!m) return null;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return null;
  }
}
function isPower(): boolean {
  return route.value === "#/power";
}

// Non-destructive global error banner: surface uncaught errors without wiping
// the active view (which would trap users on benign ResizeObserver/extension
// errors inside the fnOS iframe).
const runtimeErr = ref<string | null>(null);
function onWindowError(ev: ErrorEvent) {
  const msg = ev?.message || "";
  if (/ResizeObserver loop/i.test(msg)) return;
  runtimeErr.value = msg || "页面脚本出现异常";
}
function onUnhandledRejection(ev: PromiseRejectionEvent) {
  const msg = (ev?.reason as Error)?.message || (typeof ev?.reason === "string" ? ev.reason : "");
  runtimeErr.value = msg || "请求处理失败";
}
onMounted(() => {
  window.addEventListener("hashchange", onHash);
  window.addEventListener("error", onWindowError);
  window.addEventListener("unhandledrejection", onUnhandledRejection);
});
onUnmounted(() => {
  window.removeEventListener("hashchange", onHash);
  window.removeEventListener("error", onWindowError);
  window.removeEventListener("unhandledrejection", onUnhandledRejection);
});
function reloadPage() {
  runtimeErr.value = null;
  location.reload();
}
</script>

<template>
  <div class="shell">
    <nav class="tabbar" aria-label="主导航">
      <button type="button" class="nav-brand" title="返回磁盘总览" @click="goHome">
        <span class="nav-logo"><IconDisk :size="15" /></span>
        <span class="nav-title">磁盘高级管理</span>
      </button>
      <div class="nav-tabs">
        <button type="button" class="tab" :class="{ on: !diskId() && !isPower() }" @click="goHome">磁盘总览</button>
        <button type="button" class="tab" :class="{ on: isPower() }" @click="goPower">电源控制</button>
        <span v-if="diskId()" class="nav-crumb" :title="'当前查看：' + diskId()">
          <span class="crumb-sep">/</span><span class="crumb-id">{{ diskId() }}</span>
        </span>
      </div>
      <span v-if="version" class="ver" :title="'磁盘高级管理 版本 ' + version">v{{ version }}</span>
    </nav>
    <div v-if="runtimeErr" class="err-banner" role="alert">
      <span>页面出现异常：{{ runtimeErr }}</span>
      <button type="button" class="btn sm" @click="runtimeErr = null">忽略</button>
      <button type="button" class="btn sm primary" @click="reloadPage">重新加载</button>
    </div>
    <Detail v-if="diskId()" :key="diskId()!" :id="diskId()!" @back="goHome" />
    <Power v-else-if="isPower()" @open="go" />
    <Overview v-else @open="go" />
  </div>
</template>

<style scoped>
.tabbar {
  position: sticky; top: 0; z-index: 50;
  display: flex; align-items: center; gap: 14px;
  margin: -22px -24px 16px; padding: 8px 24px 0;
  border-bottom: 1px solid var(--line-soft);
  background: var(--tabbar-bg);
  backdrop-filter: blur(14px) saturate(1.15);
  -webkit-backdrop-filter: blur(14px) saturate(1.15);
}
.nav-brand {
  display: inline-flex; align-items: center; gap: 8px;
  background: none; border: none; padding: 0 2px 8px 0; cursor: pointer;
  color: var(--ink); font-family: var(--font-sans); flex: none;
}
.nav-brand:hover .nav-title { color: var(--acc); }
.nav-logo {
  width: 26px; height: 26px; border-radius: 7px; flex: none;
  display: grid; place-items: center;
  background: linear-gradient(145deg, #173b45, #0e1b22);
  border: 1px solid rgba(63,193,212,.35); color: var(--acc);
}
.nav-title { font-size: 14px; font-weight: 700; letter-spacing: .2px; transition: color .15s; }
.nav-tabs { display: flex; align-items: center; gap: 4px; min-width: 0; }
.tab {
  background: none; border: none; border-bottom: 2px solid transparent;
  color: var(--ink-3); font-size: 13.5px; font-weight: 700; font-family: var(--font-sans);
  padding: 6px 12px 10px; cursor: pointer; letter-spacing: .3px; white-space: nowrap;
}
.tab:hover { color: var(--ink); }
.tab.on { color: var(--acc); border-bottom-color: var(--acc); }
.nav-crumb {
  display: inline-flex; align-items: center; gap: 5px; min-width: 0;
  padding: 0 6px 8px; font-family: var(--font-mono); font-size: 12px;
  color: var(--ink-2); font-weight: 600; max-width: 160px;
}
.crumb-sep { color: var(--ink-3); flex: none; }
.crumb-id { display: block; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ver {
  margin-left: auto; align-self: center; margin-bottom: 8px;
  font-family: var(--font-mono); font-size: 11px; font-weight: 700;
  color: var(--ink-3); background: var(--panel-3); border: 1px solid var(--line);
  padding: 2px 8px; border-radius: 999px; letter-spacing: .3px; flex: none;
}
.err-banner {
  display: flex; align-items: center; gap: 10px; flex-wrap: wrap;
  margin-bottom: 14px; padding: 10px 13px; border-radius: var(--radius-sm);
  border: 1px solid rgba(236,91,82,.4); background: rgba(236,91,82,.12);
  color: var(--crit); font-size: 12.5px;
}
.err-banner > span { flex: 1; min-width: 180px; }
@media (max-width: 860px) {
  .tabbar { margin: -16px -14px 14px; padding: 8px 14px 0; gap: 8px; }
}
@media (max-width: 520px) {
  .nav-title { display: none; }
  .tab { padding: 6px 9px 10px; font-size: 13px; }
}
@media (max-width: 420px) {
  .ver { display: none; }
}
</style>
