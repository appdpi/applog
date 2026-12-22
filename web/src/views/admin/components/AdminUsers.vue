<script setup lang="ts">
import AppTable from "@/components/AppTable/index.vue";
import { computed, onMounted, reactive, ref } from "vue";
import { useMediaQuery } from "@vueuse/core";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  createUser,
  deleteUser,
  getAdminSettings,
  getUsers,
  saveAuthSettings,
  updateUser,
  type AdminUser,
  type AuthSettings
} from "@/api/admin";
import { useUserStoreHook } from "@/store/modules/user";
import { formatTimestamp } from "@/utils/time";

const narrow = useMediaQuery("(max-width: 768px)");

const loading = ref(false);
const usersError = ref("");
const rows = ref<AdminUser[]>([]);
const currentUser = computed(() => useUserStoreHook().username);

const createVisible = ref(false);
const createSaving = ref(false);
type Role = "admin" | "data_admin" | "viewer";
const createForm = reactive({ username: "", password: "", role: "viewer" as Role });
const createErrors = reactive({ username: "", password: "" });
const editPasswordError = ref("");

const editVisible = ref(false);
const editSaving = ref(false);
const editTarget = ref<AdminUser | null>(null);
const editForm = reactive({ role: "viewer" as Role, disabled: false, password: "" });

const auth = reactive<AuthSettings>({ max_failed: 5, lock_minutes: 15 });
const authLoading = ref(false);
const authError = ref("");
const authLoaded = ref(false);
const savingAuth = ref(false);

const roleLabel = (role: string) =>
  ({ admin: "系统管理员", data_admin: "数据管理员", viewer: "只读查看" })[role] ?? role;
const roleTagType = (role: string) =>
  role === "admin" ? "warning" : role === "data_admin" ? "primary" : "info";
const enabledAdmins = computed(() => rows.value.filter(row => row.role === "admin" && !row.disabled).length);
const editIsLastAdmin = computed(
  () => editTarget.value?.role === "admin" && !editTarget.value.disabled && enabledAdmins.value <= 1
);

async function loadAuth() {
  authLoading.value = true;
  authError.value = "";
  try {
    const s = await getAdminSettings();
    if (s?.auth_error) throw new Error(s.auth_error);
    if (!s?.auth) throw new Error("登录策略读取失败");
    Object.assign(auth, s.auth);
    authLoaded.value = true;
  } catch (err) {
    authLoaded.value = false;
    authError.value = err instanceof Error ? err.message : "登录策略读取失败";
  } finally {
    authLoading.value = false;
  }
}

async function saveAuth() {
  if (!authLoaded.value || authError.value) return;
  savingAuth.value = true;
  try {
    await saveAuthSettings({ ...auth });
    ElMessage.success("登录策略已保存");
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "保存失败");
  } finally {
    savingAuth.value = false;
  }
}

function isLocked(row: AdminUser) {
  return Boolean(row.locked_until && new Date(row.locked_until).getTime() > Date.now());
}

async function load() {
  loading.value = true;
  usersError.value = "";
  try {
    rows.value = (await getUsers())?.rows ?? [];
  } catch (err) {
    rows.value = [];
    usersError.value = err instanceof Error ? err.message : "加载用户失败";
  } finally {
    loading.value = false;
  }
}

function validateCreate() {
  createErrors.username = createForm.username.trim() ? "" : "请输入用户名";
  createErrors.password = createForm.password.length >= 6 ? "" : "密码至少 6 位";
  return !createErrors.username && !createErrors.password;
}

function openCreate() {
  createForm.username = "";
  createForm.password = "";
  createForm.role = "viewer";
  createErrors.username = "";
  createErrors.password = "";
  createVisible.value = true;
}

async function submitCreate() {
  if (!validateCreate()) return;
  createSaving.value = true;
  try {
    await createUser({
      username: createForm.username.trim(),
      password: createForm.password,
      role: createForm.role
    });
    ElMessage.success("用户已创建");
    createVisible.value = false;
    await load();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "创建用户失败");
  } finally {
    createSaving.value = false;
  }
}

function openEdit(row: AdminUser) {
  editTarget.value = row;
  editForm.role = (["admin", "data_admin", "viewer"].includes(row.role) ? row.role : "viewer") as Role;
  editForm.disabled = row.disabled;
  editForm.password = "";
  editPasswordError.value = "";
  editVisible.value = true;
}

function canDeleteUser(row: AdminUser): boolean {
  if (row.username === currentUser.value) return false;
  if (row.role === "admin" && !row.disabled && enabledAdmins.value <= 1) return false;
  return true;
}

async function removeUser(row: AdminUser) {
  if (!canDeleteUser(row)) {
    ElMessage.warning(row.username === currentUser.value ? "不能删除当前登录账号" : "不能删除最后一个可用管理员");
    return;
  }
  try {
    await ElMessageBox.confirm(
      `删除用户「${row.username}」后，该账号的保存视图会一并删除，现有登录立即失效；审计日志保留。确定删除？`,
      "删除用户",
      {
        type: "warning",
        confirmButtonText: "删除",
        cancelButtonText: "取消",
        confirmButtonClass: "el-button--danger"
      }
    );
  } catch {
    return;
  }
  try {
    await deleteUser(row.username);
    ElMessage.success("用户已删除");
    await load();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "删除用户失败");
  }
}

async function submitEdit() {
  if (!editTarget.value) return;
  editPasswordError.value =
    editForm.password && editForm.password.length < 6 ? "密码至少 6 位" : "";
  if (editPasswordError.value) return;
  if (editTarget.value.username === currentUser.value && editForm.role !== editTarget.value.role) {
    ElMessage.warning("不能修改当前账号角色");
    return;
  }
  if (editIsLastAdmin.value && (editForm.role !== "admin" || editForm.disabled)) {
    ElMessage.warning("不能降级或禁用最后一个可用管理员");
    return;
  }
  editSaving.value = true;
  try {
    await updateUser(editTarget.value.username, {
      role: editForm.role,
      disabled: editForm.disabled,
      ...(editForm.password ? { password: editForm.password } : {})
    });
    ElMessage.success("用户已更新");
    editVisible.value = false;
    await load();
  } catch (err) {
    ElMessage.error(err instanceof Error ? err.message : "更新用户失败");
  } finally {
    editSaving.value = false;
  }
}

onMounted(() => {
  load();
  loadAuth();
});
</script>

<template>
  <div class="users">
    <div class="toolbar">
      <div class="hint">
        系统管理员管理用户与配置；数据管理员管理存储与删除；只读用户只能查询与导出。最后一个可用管理员不能降级或禁用。
      </div>
      <div class="toolbar-actions">
        <el-button :loading="loading" @click="load">刷新</el-button>
        <el-button type="primary" @click="openCreate">新建用户</el-button>
      </div>
    </div>

    <el-alert v-if="usersError" type="error" :title="usersError" :closable="false" show-icon>
      <template #default>
        <el-button link type="primary" @click="load">重新加载</el-button>
      </template>
    </el-alert>

    <el-card shadow="never" class="table-card">
      <div class="table-fill">
        <AppTable
          :data="rows"
          :loading="loading"
          max-height="243"
          size="medium"
          show-overflow
          :empty-text="usersError ? '用户列表加载失败' : '暂无用户'"
        >
          <vxe-column field="username" title="用户名" min-width="160" />
          <vxe-column field="role" title="角色" width="110">
            <template #default="{ row }">
              <el-tag :type="roleTagType(row.role)" size="small">
                {{ roleLabel(row.role) }}
              </el-tag>
            </template>
          </vxe-column>
          <vxe-column field="disabled" title="状态" width="170">
            <template #default="{ row }">
              <el-tag v-if="row.disabled" type="danger" size="small">已禁用</el-tag>
              <el-tag v-else-if="isLocked(row)" type="warning" size="small">
                锁定至 {{ formatTimestamp(row.locked_until) }}
              </el-tag>
              <el-tag v-else type="success" size="small">正常</el-tag>
              <span v-if="row.failed_attempts > 0" class="self-tip">失败 {{ row.failed_attempts }} 次</span>
            </template>
          </vxe-column>
          <vxe-column field="created_at" title="创建时间" width="190">
            <template #default="{ row }">{{ formatTimestamp(row.created_at) }}</template>
          </vxe-column>
          <vxe-column field="updated_at" title="更新时间" width="190">
            <template #default="{ row }">{{ formatTimestamp(row.updated_at) }}</template>
          </vxe-column>
          <vxe-column title="操作" :width="narrow ? 100 : 150" fixed="right" align="center">
            <template #default="{ row }">
              <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
              <el-button
                link
                type="danger"
                :disabled="!canDeleteUser(row)"
                :title="row.username === currentUser ? '不能删除当前登录账号' : (!canDeleteUser(row) ? '不能删除最后一个可用管理员' : '')"
                @click="removeUser(row)"
              >删除</el-button>
            </template>
          </vxe-column>
        </AppTable>
      </div>
    </el-card>

    <el-card v-loading="authLoading" shadow="never" class="auth-card">
      <template #header>
        <div class="toolbar">
          <span class="auth-title">登录失败锁定</span>
        </div>
      </template>
      <el-alert v-if="authError" type="error" :title="authError" :closable="false" show-icon>
        <template #default>
          <el-button link type="primary" @click="loadAuth">重新加载</el-button>
        </template>
      </el-alert>
      <div v-else-if="authLoaded" class="auth-row">
        <span>连续失败</span>
        <el-input-number v-model="auth.max_failed" :min="1" :max="20" />
        <span>次后锁定</span>
        <el-input-number v-model="auth.lock_minutes" :min="1" :max="1440" />
        <span>分钟；成功登录后计数清零。</span>
      </div>
      <div class="auth-actions">
        <el-button
          type="primary"
          :loading="savingAuth"
          :disabled="authLoading || !!authError"
          @click="saveAuth"
        >保存策略</el-button>
      </div>
    </el-card>

    <el-dialog v-model="createVisible" title="新建用户" width="min(420px, calc(100vw - 24px))">
      <el-form label-width="80px">
        <el-form-item label="用户名" :error="createErrors.username">
          <el-input
            v-model="createForm.username"
            autocomplete="off"
            @input="createErrors.username = ''"
          />
        </el-form-item>
        <el-form-item label="密码" :error="createErrors.password">
          <el-input
            v-model="createForm.password"
            type="password"
            show-password
            autocomplete="new-password"
            @input="createErrors.password = ''"
          />
        </el-form-item>
        <el-form-item label="角色">
          <el-radio-group v-model="createForm.role">
            <el-radio value="viewer">只读查看</el-radio>
            <el-radio value="data_admin">数据管理员</el-radio>
            <el-radio value="admin">系统管理员</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">取消</el-button>
        <el-button type="primary" :loading="createSaving" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑用户" width="min(420px, calc(100vw - 24px))">
      <el-form label-width="80px">
        <el-form-item label="用户名">
          <el-input :model-value="editTarget?.username" disabled />
        </el-form-item>
        <el-form-item label="角色">
          <el-radio-group
            v-model="editForm.role"
            :disabled="editIsLastAdmin || editTarget?.username === currentUser"
          >
            <el-radio value="viewer">只读查看</el-radio>
            <el-radio value="data_admin">数据管理员</el-radio>
            <el-radio value="admin">系统管理员</el-radio>
          </el-radio-group>
          <span v-if="editTarget?.username === currentUser" class="self-tip">不能修改当前账号角色</span>
          <span v-else-if="editIsLastAdmin" class="self-tip">最后一个可用管理员</span>
        </el-form-item>
        <el-form-item label="禁用">
          <el-switch
            v-model="editForm.disabled"
            :disabled="editTarget?.username === currentUser || editIsLastAdmin"
          />
          <span v-if="editTarget?.username === currentUser" class="self-tip">不能禁用当前账号</span>
          <span v-else-if="editIsLastAdmin" class="self-tip">不能禁用最后一个可用管理员</span>
        </el-form-item>
        <el-form-item label="重置密码" :error="editPasswordError">
          <el-input
            v-model="editForm.password"
            type="password"
            show-password
            placeholder="留空则不修改"
            autocomplete="new-password"
            @input="editPasswordError = ''"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">取消</el-button>
        <el-button type="primary" :loading="editSaving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.users { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
.users > .table-card { flex: 0 0 auto; }
.users .table-fill { flex: 0 0 auto; height: auto; }
.auth-card { flex: 0 0 auto; border-radius: var(--rp-radius-card); }
.auth-card :deep(.el-card__header) { min-height: 46px; padding: 10px 20px; }
.auth-card :deep(.el-card__body) { padding: 16px 20px; }
.auth-title { font-size: 13px; font-weight: 600; color: var(--app-title); }
.toolbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; }
.toolbar-actions { display: flex; gap: 8px; }
.hint { color: var(--app-muted); font-size: 12px; }
.self-tip { margin-left: 8px; color: var(--app-muted); font-size: 12px; }
.auth-row { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; min-height: 32px; font-size: 13px; color: var(--app-text-secondary); }
.auth-actions { display: flex; justify-content: flex-start; margin-top: 12px; }
:deep(.el-radio-group) { flex-wrap: wrap; gap: 4px 12px; }
</style>
