<script setup lang="ts">
import { computed } from "vue";
import { tempThresholds, type DeviceType, type TempHistory } from "../api";

// Visual min–current–max temperature band using the SCT on-disk history.
// Scale runs from 0 to the media's critical temp so warn/crit markers line up
// with the same thresholds used across the app.
const props = defineProps<{ history: TempHistory; type: DeviceType }>();

const th = computed(() => tempThresholds(props.type));

const scale = computed(() =>
  Math.max(th.value.crit, props.history.max, props.history.current, 1),
);

function pos(t: number): number {
  return Math.max(0, Math.min(100, (t / scale.value) * 100));
}

const warnPos = computed(() => pos(th.value.warn));
const critPos = computed(() => pos(th.value.crit));
const hasMin = computed(() => props.history.min > 0);
const hasMax = computed(() => props.history.max > 0);
const rangeSpan = computed(() => {
  if (!hasMin.value || !hasMax.value) return null;
  const lo = Math.min(props.history.min, props.history.max);
  const hi = Math.max(props.history.min, props.history.max);
  const left = pos(lo);
  const right = pos(hi);
  return { left, width: Math.max(0.8, right - left) };
});
const curColor = computed(() => {
  const t = props.history.current;
  if (t >= th.value.crit) return "var(--crit)";
  if (t >= th.value.warn) return "var(--warn)";
  return "var(--good)";
});
</script>

<template>
  <div class="trb">
    <div
      class="trb-bar"
      role="img"
      :aria-label="`温度：当前 ${history.current || '-'}°C，历史 ${hasMin ? history.min : '-'} 至 ${hasMax ? history.max : '-'}°C，警戒 ${th.warn}°C，临界 ${th.crit}°C`"
    >
      <span
        v-if="rangeSpan"
        class="trb-span"
        :style="{ left: rangeSpan.left + '%', width: rangeSpan.width + '%' }"
      ></span>
      <span class="trb-tick warn" :style="{ left: warnPos + '%' }" :title="`警戒 ${th.warn}°C`"></span>
      <span class="trb-tick crit" :style="{ left: critPos + '%' }" :title="`临界 ${th.crit}°C`"></span>
      <span v-if="hasMin" class="trb-mk min" :style="{ left: pos(history.min) + '%' }" :title="`历史最低 ${history.min}°C`"></span>
      <span v-if="hasMax" class="trb-mk max" :style="{ left: pos(history.max) + '%' }" :title="`历史最高 ${history.max}°C`"></span>
      <span v-if="history.current > 0" class="trb-mk cur" :style="{ left: pos(history.current) + '%', background: curColor }" :title="`当前 ${history.current}°C`"></span>
    </div>
    <div class="trb-ticks-row" aria-hidden="true">
      <span
        class="trb-tlabel warn"
        :style="{ left: warnPos + '%', transform: (critPos - warnPos < 22) ? 'translateX(-95%)' : 'translateX(-50%)' }"
      >警戒 {{ th.warn }}°</span>
      <span
        class="trb-tlabel crit"
        :style="{ left: critPos + '%', transform: critPos > 90 ? 'translateX(-100%)' : 'translateX(-50%)' }"
      >临界 {{ th.crit }}°</span>
    </div>
    <div class="trb-labels">
      <span class="min" v-if="hasMin">最低 {{ history.min }}°C</span>
      <span class="cur" v-if="history.current > 0" :style="{ color: curColor }">当前 {{ history.current }}°C</span>
      <span class="max" v-if="hasMax">最高 {{ history.max }}°C</span>
      <span class="trb-th-mobile">警戒 {{ th.warn }}° / 临界 {{ th.crit }}°</span>
    </div>
  </div>
</template>

<style scoped>
.trb { padding: 4px 7px 0; }
.trb-bar {
  position: relative; height: 10px; border-radius: 5px;
  background: linear-gradient(90deg, rgba(63,193,212,.18), rgba(67,201,117,.16) 45%, rgba(232,168,62,.2) 72%, rgba(236,91,82,.24));
  border: 1px solid var(--line-soft);
}
.trb-span {
  position: absolute; top: 1px; bottom: 1px; border-radius: 4px;
  background: linear-gradient(90deg, rgba(63,193,212,.72), rgba(67,201,117,.7), rgba(232,168,62,.82));
}
.trb-tick { position: absolute; top: -3px; bottom: -3px; width: 2px; border-radius: 1px; z-index: 1; }
.trb-tick.warn { background: rgba(232,168,62,.8); }
.trb-tick.crit { background: rgba(236,91,82,.9); }
.trb-mk {
  position: absolute; top: 50%; width: 10px; height: 10px; border-radius: 50%;
  transform: translate(-50%, -50%); border: 2px solid var(--bg-1); z-index: 2;
}
.trb-mk.min { background: var(--acc); }
.trb-mk.cur { width: 13px; height: 13px; box-shadow: 0 0 8px currentColor; z-index: 3; }
.trb-mk.max { background: var(--warn); }
.trb-ticks-row {
  position: relative; height: 16px; margin-top: 4px;
  font-size: 10.5px; font-family: var(--font-mono);
}
.trb-tlabel {
  position: absolute; top: 0; transform: translateX(-50%); white-space: nowrap;
}
.trb-tlabel.warn { color: rgba(232,168,62,.85); }
.trb-tlabel.crit { color: rgba(236,91,82,.9); }
.trb-labels { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 6px 12px; margin-top: 4px; font-size: 11.5px; font-family: var(--font-mono); }
.trb-labels .min { color: var(--acc); }
.trb-labels .max { color: var(--warn); }
.trb-labels:empty { display: none; }
.trb-th-mobile { display: none; color: var(--ink-3); }
@media (max-width: 480px) {
  .trb-ticks-row { display: none; }
  .trb-th-mobile { display: inline; }
}
</style>
