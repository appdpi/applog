<script setup lang="ts">
import { match } from "pinyin-pro";
import { getConfig } from "@/config";
import { useRouter } from "vue-router";
import SearchResult from "./SearchResult.vue";
import SearchFooter from "./SearchFooter.vue";
import { useNav } from "@/layout/hooks/useNav";
import SearchHistory from "./SearchHistory.vue";
import type { optionsItem, dragItem } from "../types";
import { ref, computed, shallowRef, watch } from "vue";
import { useDebounceFn, onKeyStroke } from "@vueuse/core";
import { usePermissionStoreHook } from "@/store/modules/permission";
import { cloneDeep, isAllEmpty, storageLocal } from "@pureadmin/utils";
import SearchIcon from "~icons/ri/search-line";
import { searchObjects, type GlobalSearchItem } from "@/api/applog";
import { profileTarget } from "@/utils/profileTarget";

interface Props {
  /** 弹窗显隐 */
  value: boolean;
}

interface Emits {
  (e: "update:value", val: boolean): void;
}

const { device } = useNav();
const emit = defineEmits<Emits>();
const props = withDefaults(defineProps<Props>(), {});

const router = useRouter();

const HISTORY_TYPE = "history";
const COLLECT_TYPE = "collect";
const LOCALEHISTORYKEY = "menu-search-history";
const LOCALECOLLECTKEY = "menu-search-collect";

const keyword = ref("");
const resultRef = ref();
const historyRef = ref();
const scrollbarRef = ref();
const activePath = ref("");
const historyPath = ref("");
const resultOptions = shallowRef<any[]>([]);
const historyOptions = shallowRef([]);
const searchSeq = ref(0);
const searching = ref(false);
const handleSearch = useDebounceFn(search, 300);
const historyNum = getConfig().MenuSearchHistory;
const inputRef = ref<HTMLInputElement | null>(null);

/** 菜单树形结构 */
const menusData = computed(() => {
  return cloneDeep(usePermissionStoreHook().wholeMenus);
});

const show = computed({
  get() {
    return props.value;
  },
  set(val: boolean) {
    emit("update:value", val);
  }
});

watch(
  () => props.value,
  newValue => {
    if (newValue) getHistory();
  }
);

const showSearchResult = computed(() => {
  return keyword.value && resultOptions.value.length > 0;
});

const showSearchHistory = computed(() => {
  return !keyword.value && historyOptions.value.length > 0;
});

const showSearching = computed(() => {
  return searching.value && resultOptions.value.length === 0;
});

const showEmpty = computed(() => {
  return (
    !searching.value &&
    ((!keyword.value && historyOptions.value.length === 0) ||
      (keyword.value && resultOptions.value.length === 0))
  );
});

function getStorageItem(key) {
  return storageLocal().getItem<optionsItem[]>(key) || [];
}

function setStorageItem(key, value) {
  storageLocal().setItem(key, value);
}

/** 将菜单树形结构扁平化为一维数组，用于菜单查询 */
function flatTree(arr) {
  const res = [];
  function deep(arr) {
    arr.forEach(item => {
      res.push(item);
      item.children && deep(item.children);
    });
  }
  deep(arr);
  return res;
}

function profileOption(item: GlobalSearchItem) {
  const icons: Record<string, string> = {
    app: "ep/box",
    device: "ep/monitor",
    domain: "ep/aim",
    peer: "ep/share"
  };
  return {
    // 用路由 path 而不是 href：hash 模式下 href 自带 #，再 router.push 会拼出双 hash。
    path: router.resolve(profileTarget(item.kind, item.key)).path,
    meta: {
      title: item.title,
      subtitle: item.subtitle,
      icon: icons[item.kind]
    }
  };
}

/** 查询：页面/菜单即时匹配，同时异步搜索有画像的对象。 */
async function search() {
  const q = keyword.value.trim();
  const seq = ++searchSeq.value;
  if (!q) {
    searching.value = false;
    resultOptions.value = [];
    activePath.value = "";
    return;
  }
  const flatMenusData = flatTree(menusData.value);
  const menuOptions = flatMenusData.filter(menu => {
    const title = (menu.meta?.title ?? "").toLocaleLowerCase();
    const lower = q.toLocaleLowerCase();
    return title.includes(lower) || !isAllEmpty(match(title, lower));
  });
  resultOptions.value = menuOptions;
  activePath.value = menuOptions[0]?.path ?? "";
  searching.value = true;
  try {
    const res = await searchObjects(q, 8);
    if (seq !== searchSeq.value) return;
    const profileOptions = (res?.items ?? []).map(profileOption);
    resultOptions.value = [...menuOptions, ...profileOptions];
    activePath.value = resultOptions.value[0]?.path ?? "";
  } catch {
    // 对象搜索失败时保留页面/菜单结果，不打断全局搜索入口。
  } finally {
    if (seq === searchSeq.value) searching.value = false;
  }
}

function handleClose() {
  show.value = false;
  searchSeq.value += 1;
  searching.value = false;
  /** 延时处理防止用户看到某些操作 */
  setTimeout(() => {
    resultOptions.value = [];
    historyPath.value = "";
    keyword.value = "";
  }, 200);
}

function scrollTo(index) {
  const ref = resultOptions.value.length ? resultRef.value : historyRef.value;
  const scrollTop = ref.handleScroll(index);
  scrollbarRef.value.setScrollTop(scrollTop);
}

/** 获取当前选项和路径 */
function getCurrentOptionsAndPath() {
  const isResultOptions = resultOptions.value.length > 0;
  const options = isResultOptions ? resultOptions.value : historyOptions.value;
  const currentPath = isResultOptions ? activePath.value : historyPath.value;
  return { options, currentPath, isResultOptions };
}

/** 更新路径并滚动到指定项 */
function updatePathAndScroll(newIndex, isResultOptions) {
  if (isResultOptions) {
    activePath.value = resultOptions.value[newIndex].path;
  } else {
    historyPath.value = historyOptions.value[newIndex].path;
  }
  scrollTo(newIndex);
}

/** key up */
function handleUp() {
  const { options, currentPath, isResultOptions } = getCurrentOptionsAndPath();
  if (options.length === 0) return;
  const index = options.findIndex(item => item.path === currentPath);
  const prevIndex = (index - 1 + options.length) % options.length;
  updatePathAndScroll(prevIndex, isResultOptions);
}

/** key down */
function handleDown() {
  const { options, currentPath, isResultOptions } = getCurrentOptionsAndPath();
  if (options.length === 0) return;
  const index = options.findIndex(item => item.path === currentPath);
  const nextIndex = (index + 1) % options.length;
  updatePathAndScroll(nextIndex, isResultOptions);
}

/** key enter */
function handleEnter() {
  const { options, currentPath, isResultOptions } = getCurrentOptionsAndPath();
  if (options.length === 0 || currentPath === "") return;
  const index = options.findIndex(item => item.path === currentPath);
  if (index === -1) return;
  if (isResultOptions) {
    saveHistory();
  } else {
    updateHistory();
  }
  router.push(options[index].path);
  handleClose();
}

/** 删除历史记录 */
function handleDelete(item) {
  const key = item.type === HISTORY_TYPE ? LOCALEHISTORYKEY : LOCALECOLLECTKEY;
  let list = getStorageItem(key);
  list = list.filter(listItem => listItem.path !== item.path);
  setStorageItem(key, list);
  getHistory();
}

/** 收藏历史记录 */
function handleCollect(item) {
  let searchHistoryList = getStorageItem(LOCALEHISTORYKEY);
  let searchCollectList = getStorageItem(LOCALECOLLECTKEY);
  searchHistoryList = searchHistoryList.filter(
    historyItem => historyItem.path !== item.path
  );
  setStorageItem(LOCALEHISTORYKEY, searchHistoryList);
  if (!searchCollectList.some(collectItem => collectItem.path === item.path)) {
    searchCollectList.unshift({ ...item, type: COLLECT_TYPE });
    setStorageItem(LOCALECOLLECTKEY, searchCollectList);
  }
  getHistory();
}

/** 存储搜索记录 */
function saveHistory() {
  const { path, meta } = resultOptions.value.find(
    item => item.path === activePath.value
  );
  const searchHistoryList = getStorageItem(LOCALEHISTORYKEY);
  const searchCollectList = getStorageItem(LOCALECOLLECTKEY);
  const isCollected = searchCollectList.some(item => item.path === path);
  const existingIndex = searchHistoryList.findIndex(item => item.path === path);
  if (!isCollected) {
    if (existingIndex !== -1) searchHistoryList.splice(existingIndex, 1);
    if (searchHistoryList.length >= historyNum) searchHistoryList.pop();
    searchHistoryList.unshift({ path, meta, type: HISTORY_TYPE });
    storageLocal().setItem(LOCALEHISTORYKEY, searchHistoryList);
  }
}

/** 更新存储的搜索记录 */
function updateHistory() {
  let searchHistoryList = getStorageItem(LOCALEHISTORYKEY);
  const historyIndex = searchHistoryList.findIndex(
    item => item.path === historyPath.value
  );
  if (historyIndex !== -1) {
    const [historyItem] = searchHistoryList.splice(historyIndex, 1);
    searchHistoryList.unshift(historyItem);
    setStorageItem(LOCALEHISTORYKEY, searchHistoryList);
  }
}

/** 获取本地历史记录 */
function getHistory() {
  const searchHistoryList = getStorageItem(LOCALEHISTORYKEY);
  const searchCollectList = getStorageItem(LOCALECOLLECTKEY);
  historyOptions.value = [...searchHistoryList, ...searchCollectList];
  historyPath.value = historyOptions.value[0]?.path;
}

/** 拖拽改变收藏顺序 */
function handleDrag(item: dragItem) {
  const searchCollectList = getStorageItem(LOCALECOLLECTKEY);
  const [reorderedItem] = searchCollectList.splice(item.oldIndex, 1);
  searchCollectList.splice(item.newIndex, 0, reorderedItem);
  storageLocal().setItem(LOCALECOLLECTKEY, searchCollectList);
  historyOptions.value = [
    ...getStorageItem(LOCALEHISTORYKEY),
    ...getStorageItem(LOCALECOLLECTKEY)
  ];
  historyPath.value = reorderedItem.path;
}

onKeyStroke("Enter", handleEnter);
onKeyStroke("ArrowUp", handleUp);
onKeyStroke("ArrowDown", handleDown);
</script>

<template>
  <el-dialog
    v-model="show"
    top="10vh"
    class="pure-search-dialog app-search-dialog"
    :show-close="false"
    :width="device === 'mobile' ? 'calc(100vw - 24px)' : '560px'"
    :before-close="handleClose"
    append-to-body
    @opened="inputRef.focus()"
    @closed="inputRef.blur()"
  >
    <div class="search-box">
      <el-input
        ref="inputRef"
        v-model="keyword"
        class="search-input"
        size="large"
        clearable
        placeholder="搜索页面、应用、内网IP、对端IP、域名…"
        @input="handleSearch"
      >
        <template #prefix>
          <IconifyIconOffline :icon="SearchIcon" class="search-input__icon" />
        </template>
      </el-input>
      <kbd class="search-box__esc">ESC</kbd>
    </div>
    <div class="search-content">
      <el-scrollbar ref="scrollbarRef" max-height="calc(80vh - 160px)">
        <div v-if="showSearching" class="search-empty">
          <p class="search-empty__title">正在搜索…</p>
        </div>
        <div v-else-if="showEmpty" class="search-empty">
          <div class="search-empty__icon">
            <IconifyIconOffline :icon="SearchIcon" />
          </div>
          <p class="search-empty__title">
            {{ keyword ? "没有匹配的结果" : "输入页面、应用、IP 或域名" }}
          </p>
          <p class="search-empty__hint">
            {{ keyword ? "可搜索页面、应用名/ID、内网 IP、对端 IP、域名" : "支持中文、拼音与 Ctrl K 快速唤起" }}
          </p>
        </div>
        <SearchHistory
          v-if="showSearchHistory"
          ref="historyRef"
          v-model:value="historyPath"
          :options="historyOptions"
          @click="handleEnter"
          @delete="handleDelete"
          @collect="handleCollect"
          @drag="handleDrag"
        />
        <SearchResult
          v-if="showSearchResult"
          ref="resultRef"
          v-model:value="activePath"
          :options="resultOptions"
          @click="handleEnter"
        />
      </el-scrollbar>
    </div>
    <SearchFooter :total="resultOptions.length" />
  </el-dialog>
</template>

<style lang="scss" scoped>
.search-box {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 14px 16px;
  border-bottom: 1px solid var(--rp-line);
}

.search-box :deep(.search-input .el-input__wrapper) {
  min-height: 44px;
  padding: 0 12px;
  background: var(--rp-overlay);
  border-radius: 10px;
  box-shadow: 0 0 0 1px transparent inset !important;
}

.search-box :deep(.search-input .el-input__wrapper.is-focus) {
  box-shadow: 0 0 0 1px var(--rp-pine) inset !important;
}

.search-box :deep(.search-input .el-input__inner) {
  height: 42px;
  font-size: 15px;
}

.search-box :deep(.search-input__icon) {
  width: 20px;
  height: 20px;
  margin-right: 8px;
  color: var(--rp-pine);
}

.search-box__esc {
  flex: 0 0 auto;
  padding: 4px 7px;
  color: var(--rp-subtle);
  background: var(--rp-surface);
  border: 1px solid var(--rp-line);
  border-radius: 5px;
  font-family: var(--rp-font-mono);
  font-size: 10px;
  line-height: 1;
}

.search-content {
  padding: 10px 12px 14px;
}

.search-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  min-height: 220px;
  padding: 26px 16px;
  text-align: center;
}

.search-empty__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 48px;
  height: 48px;
  margin-bottom: 12px;
  color: var(--rp-subtle);
  background: var(--rp-overlay);
  border-radius: 50%;
}

.search-empty__icon svg {
  width: 22px;
  height: 22px;
}

.search-empty__title {
  font-size: 14px;
  font-weight: 600;
  color: var(--rp-text);
}

.search-empty__hint {
  margin-top: 5px;
  font-size: 12px;
  color: var(--rp-subtle);
}
</style>
