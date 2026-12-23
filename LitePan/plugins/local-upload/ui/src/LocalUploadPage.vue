<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import AppButton from "@/components/base/AppButton.vue";
import SvgIcon from "@/components/icons/SvgIcon.vue";
import { hostConfirm, hostToast, notifyHostHeight, requestHostAPI } from "./bridge";
import type { LocalUploadMapping, LocalUploadMappings } from "./types";

const mappings = ref<LocalUploadMapping[]>([]);
const loading = ref(true);
const saving = ref(false);
const errorText = ref("");
const view = ref<"list" | "edit">("list");
const editingName = ref<string | null>(null);
const isEditing = computed(() => editingName.value !== null);
const form = reactive({ name: "", path: "" });
const formError = ref("");
const nameInput = ref<HTMLInputElement | null>(null);
const pageRef = ref<HTMLElement | null>(null);

function errorMessage(error: unknown, fallback: string) {
  return error instanceof Error && error.message ? error.message : fallback;
}

function setConfig(config: LocalUploadMappings) {
  mappings.value = Array.isArray(config.mappings) ? config.mappings : [];
}

async function load() {
  errorText.value = "";
  loading.value = true;
  try {
    setConfig(await requestHostAPI<LocalUploadMappings>("/api/open/v1/local-upload/config"));
  } catch (error) {
    errorText.value = errorMessage(error, "读取目录映射失败");
  } finally {
    loading.value = false;
    await nextTick();
    scheduleHeight();
  }
}

async function saveConfig(nextMappings: LocalUploadMapping[]) {
  // Vue 响应式代理不能直接 postMessage；转成普通对象再交给插件桥。
  const config = await requestHostAPI<LocalUploadMappings>("/api/open/v1/local-upload/config", "POST", {
    mappings: nextMappings.map((mapping) => ({ name: mapping.name, path: mapping.path })),
  });
  setConfig(config);
  return config;
}

function nextMappingName() {
  const names = new Set(mappings.value.map((mapping) => mapping.name));
  let index = 1;
  while (names.has(`映射 ${index}`)) index += 1;
  return `映射 ${index}`;
}

async function focusName() {
  await nextTick();
  nameInput.value?.focus();
  nameInput.value?.select();
}

function startAdd() {
  editingName.value = null;
  Object.assign(form, { name: nextMappingName(), path: "" });
  formError.value = "";
  view.value = "edit";
  void focusName();
}

function startEdit(mapping: LocalUploadMapping) {
  editingName.value = mapping.name;
  Object.assign(form, { name: mapping.name, path: mapping.path });
  formError.value = "";
  view.value = "edit";
  void focusName();
}

function backToList() {
  if (saving.value) return;
  view.value = "list";
  formError.value = "";
  editingName.value = null;
}

async function saveMapping() {
  const name = form.name.trim();
  const path = form.path.trim();
  if (!name) {
    formError.value = "请填写标签名";
    return;
  }
  if (!path.startsWith("/") || path === "/") {
    formError.value = "请填写以 / 开头的容器内路径，不能只填 /";
    return;
  }
  const currentName = editingName.value;
  if (mappings.value.some((mapping) => mapping.name === name && mapping.name !== currentName)) {
    formError.value = `标签「${name}」已存在`;
    return;
  }
  const nextMappings = [...mappings.value];
  if (isEditing.value) {
    const index = nextMappings.findIndex((mapping) => mapping.name === currentName);
    if (index >= 0) nextMappings[index] = { name, path };
    else nextMappings.push({ name, path });
  } else {
    nextMappings.push({ name, path });
  }
  saving.value = true;
  formError.value = "";
  try {
    await saveConfig(nextMappings);
    hostToast("success", isEditing.value ? "映射目录已保存" : "映射目录已添加");
    view.value = "list";
    editingName.value = null;
  } catch (error) {
    formError.value = errorMessage(error, "保存映射目录失败");
  } finally {
    saving.value = false;
    await nextTick();
    scheduleHeight();
  }
}

async function removeEditingMapping() {
  const name = editingName.value;
  if (!name || saving.value) return;
  let confirmed = false;
  try {
    confirmed = await hostConfirm({
      title: "删除目录映射",
      message: `确定删除「${name}」吗？删除后，文件首页不再显示这个目录。`,
      confirmText: "删除",
      cancelText: "取消",
      danger: true,
    });
  } catch (error) {
    formError.value = errorMessage(error, "删除映射目录失败");
    return;
  }
  if (!confirmed) return;
  saving.value = true;
  formError.value = "";
  try {
    await saveConfig(mappings.value.filter((mapping) => mapping.name !== name));
    hostToast("success", "映射目录已删除");
    view.value = "list";
    editingName.value = null;
  } catch (error) {
    formError.value = errorMessage(error, "删除映射目录失败");
  } finally {
    saving.value = false;
    await nextTick();
    scheduleHeight();
  }
}

let resizeObserver: ResizeObserver | null = null;
let heightFrame = 0;
function scheduleHeight() {
  cancelAnimationFrame(heightFrame);
  heightFrame = requestAnimationFrame(() => {
    const height = pageRef.value?.getBoundingClientRect().height ?? 0;
    if (height > 0) notifyHostHeight(Math.max(120, Math.ceil(height)));
  });
}

onMounted(() => {
  resizeObserver = new ResizeObserver(scheduleHeight);
  if (pageRef.value) resizeObserver.observe(pageRef.value);
  window.addEventListener("resize", scheduleHeight);
  void load();
});

onBeforeUnmount(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
  cancelAnimationFrame(heightFrame);
  window.removeEventListener("resize", scheduleHeight);
});
</script>

<template>
  <div ref="pageRef" class="lu-page">
    <div v-if="loading" class="lu-loading">正在读取目录映射…</div>
    <div v-else-if="errorText" class="lu-load-error">
      <span>{{ errorText }}</span>
      <AppButton size="sm" variant="secondary" @click="load">重试</AppButton>
    </div>

    <template v-else-if="view === 'list'">
      <header class="lu-toolbar">
        <div class="lu-title">
          <span class="lu-title__icon"><SvgIcon name="folder" :size="16" /></span>
          <h2>目录映射</h2>
          <span v-if="mappings.length" class="lu-count">{{ mappings.length }}</span>
        </div>
        <AppButton size="sm" variant="primary" :disabled="saving" @click="startAdd">添加映射</AppButton>
      </header>

      <div v-if="mappings.length" class="lu-list">
        <button
          v-for="mapping in mappings"
          :key="mapping.name"
          type="button"
          class="lu-row"
          :aria-label="`编辑映射 ${mapping.name}`"
          @click="startEdit(mapping)"
        >
          <span class="lu-row__body">
            <span class="lu-row__name">{{ mapping.name }}</span>
            <code class="lu-row__path" :title="mapping.path">{{ mapping.path }}</code>
          </span>
          <span class="lu-row__edit"><SvgIcon name="pen" :size="12" /> 编辑</span>
        </button>
      </div>
      <p v-else class="lu-empty">还没有目录映射</p>
    </template>

    <template v-else>
      <button type="button" class="lu-back" :disabled="saving" @click="backToList">
        <SvgIcon name="arrow-left" :size="12" /> 返回目录映射
      </button>

      <h2 class="lu-edit-title">{{ isEditing ? "编辑映射" : "添加映射" }}</h2>

      <div class="lu-form">
        <label class="lu-field" for="lu-mapping-name">
          <span class="lu-label">标签名</span>
          <input
            id="lu-mapping-name"
            ref="nameInput"
            v-model="form.name"
            class="lu-input"
            type="text"
            autocomplete="off"
            placeholder="例如：媒体库"
            @keydown.enter.prevent="saveMapping"
          />
        </label>
        <label class="lu-field" for="lu-mapping-path">
          <span class="lu-label">容器内路径</span>
          <input
            id="lu-mapping-path"
            v-model="form.path"
            class="lu-input lu-input--path"
            type="text"
            autocomplete="off"
            spellcheck="false"
            placeholder="/app/data/updatefiles"
            @keydown.enter.prevent="saveMapping"
          />
        </label>

        <p v-if="formError" class="lu-form-error" role="alert">{{ formError }}</p>

        <div class="lu-form-actions">
          <button v-if="isEditing" type="button" class="lu-delete" :disabled="saving" @click="removeEditingMapping">
            删除映射
          </button>
          <span class="lu-form-spacer" />
          <AppButton size="sm" variant="secondary" :disabled="saving" @click="backToList">取消</AppButton>
          <AppButton size="sm" variant="primary" :disabled="saving" @click="saveMapping">
            {{ saving ? "保存中…" : "保存映射" }}
          </AppButton>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.lu-page { max-width: 760px; margin: 0 auto; padding: 20px 22px 22px; color: var(--text); font-size: 13px; }
.lu-loading, .lu-load-error { display: grid; justify-items: center; gap: 12px; padding: 32px 16px; color: var(--text-muted); font-size: 12.5px; }
.lu-load-error { color: var(--danger); }
.lu-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding-bottom: 12px; border-bottom: 1px solid var(--border-soft); }
.lu-title { display: flex; align-items: center; gap: 8px; min-width: 0; }
.lu-title__icon { display: grid; place-items: center; width: 27px; height: 27px; border-radius: 8px; color: var(--brand); background: var(--accent-soft); }
.lu-title h2, .lu-edit-title { margin: 0; color: var(--text); font-size: 16px; font-weight: 650; }
.lu-count { padding: 1px 7px; border-radius: 999px; background: var(--surface-sunken); color: var(--text-muted); font-size: 11px; font-weight: 600; }
.lu-list { display: grid; }
.lu-row { display: flex; align-items: center; justify-content: space-between; gap: 16px; width: 100%; padding: 12px 6px; border: 0; border-bottom: 1px solid var(--border-soft); background: transparent; color: inherit; text-align: left; cursor: pointer; transition: background .14s; }
.lu-row:hover { background: var(--surface-sunken); }
.lu-row:focus-visible { outline: 2px solid color-mix(in srgb, var(--brand) 55%, transparent); outline-offset: -2px; border-radius: 6px; }
.lu-row__body { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.lu-row__name { color: var(--text); font-weight: 600; line-height: 1.4; }
.lu-row__path { display: block; overflow: hidden; color: var(--text-muted); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11.5px; line-height: 1.5; text-overflow: ellipsis; white-space: nowrap; }
.lu-row__edit { display: inline-flex; align-items: center; gap: 4px; flex: none; color: var(--text-muted); font-size: 12px; }
.lu-row:hover .lu-row__edit { color: var(--brand); }
.lu-empty { margin: 0; padding: 28px 0 8px; color: var(--text-muted); font-size: 13px; text-align: center; }
.lu-back { display: inline-flex; align-items: center; gap: 5px; padding: 0; border: 0; background: transparent; color: var(--text-muted); font: inherit; font-size: 12px; cursor: pointer; }
.lu-back:hover { color: var(--text); }
.lu-back:disabled { opacity: .55; cursor: default; }
.lu-edit-title { margin-top: 14px; }
.lu-form { display: grid; gap: 14px; max-width: 560px; padding-top: 16px; }
.lu-field { display: grid; gap: 6px; }
.lu-label { color: var(--text-regular); font-size: 12px; font-weight: 600; }
.lu-input { width: 100%; height: 38px; padding: 0 12px; border: 1px solid var(--border); border-radius: 8px; background: var(--surface-sunken); color: var(--text); font: inherit; font-size: 13px; outline: none; transition: border-color .15s, box-shadow .15s; }
.lu-input--path { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12.5px; }
.lu-input::placeholder { color: var(--text-muted); opacity: .65; }
.lu-input:focus { border-color: var(--brand); background: var(--surface); box-shadow: 0 0 0 3px color-mix(in srgb, var(--brand) 14%, transparent); }
.lu-form-error { margin: -4px 0 0; color: var(--danger); font-size: 12px; }
.lu-form-actions { display: flex; align-items: center; gap: 8px; padding-top: 2px; }
.lu-form-spacer { flex: 1; }
.lu-delete { padding: 0; border: 0; background: transparent; color: var(--text-muted); font: inherit; font-size: 12px; cursor: pointer; }
.lu-delete:hover { color: var(--danger); }
.lu-delete:disabled { opacity: .55; cursor: default; }
@media (max-width: 520px) {
  .lu-page { padding: 16px 16px 18px; }
  .lu-row { padding: 11px 2px; }
  .lu-row__edit { font-size: 0; }
  .lu-row__edit :deep(.lp-svg-icon) { width: 14px; height: 14px; }
}
</style>
