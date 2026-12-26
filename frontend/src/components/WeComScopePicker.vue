<template>
  <div class="wecom-scope-picker">
    <div class="scope-header">
      <div class="scope-header__text">
        <h3>{{ resourceType === 'agent' ? t('wecom.scope.titleAgent') : t('wecom.scope.titleKb') }}</h3>
        <p>{{ resourceType === 'agent' ? t('wecom.scope.descAgent') : t('wecom.scope.descKb') }}</p>
      </div>
      <div v-if="isServerBacked && !readonly" class="scope-header__actions">
        <t-button theme="primary" :loading="saving" @click="saveScope">
          {{ t('wecom.scope.saveBtn') }}
        </t-button>
      </div>
    </div>

    <t-loading :loading="loading">
      <!-- 模式选择卡片 -->
      <div class="scope-mode-cards">
        <div
          class="scope-mode-card"
          :class="{ 'is-active': localMode === 'all', 'is-disabled': readonly }"
          @click="!readonly && setMode('all')"
        >
          <div class="scope-mode-card__radio">
            <t-radio :checked="localMode === 'all'" :disabled="readonly" />
          </div>
          <div class="scope-mode-card__body">
            <div class="scope-mode-card__title">{{ t('wecom.scope.modeAllTitle') }}</div>
            <div class="scope-mode-card__desc">{{ t('wecom.scope.modeAllDesc') }}</div>
          </div>
        </div>

        <div
          class="scope-mode-card"
          :class="{ 'is-active': localMode === 'restricted', 'is-disabled': readonly }"
          @click="!readonly && setMode('restricted')"
        >
          <div class="scope-mode-card__radio">
            <t-radio :checked="localMode === 'restricted'" :disabled="readonly" />
          </div>
          <div class="scope-mode-card__body">
            <div class="scope-mode-card__title">{{ t('wecom.scope.modeRestrictedTitle') }}</div>
            <div class="scope-mode-card__desc">{{ t('wecom.scope.modeRestrictedDesc') }}</div>
          </div>
        </div>
      </div>

      <!-- 指定范围选择器 -->
      <div v-if="localMode === 'restricted'" class="scope-restricted-panel">
        <t-alert theme="info" :message="t('wecom.scope.unionNotice')" class="scope-union-alert" />

        <!-- 已选对象栏 -->
        <div class="selected-bar">
          <div class="selected-bar__header">
            <span class="selected-bar__title">
              {{ t('wecom.scope.selectedTitle', { count: localTargets.length }) }}
            </span>
            <t-button
              v-if="localTargets.length > 0 && !readonly"
              variant="text"
              theme="danger"
              size="small"
              @click="clearTargets"
            >
              {{ t('wecom.scope.clearAll') }}
            </t-button>
          </div>
          <div v-if="localTargets.length === 0" class="selected-bar__empty">
            {{ t('wecom.scope.selectedEmpty') }}
          </div>
          <div v-else class="selected-bar__tags">
            <t-tag
              v-for="item in localTargets"
              :key="`${item.target_type}:${item.target_id}`"
              :closable="!readonly"
              :theme="tagThemeFor(item.target_type)"
              variant="light-outline"
              size="medium"
              @close="removeTarget(item.target_type, item.target_id)"
            >
              <span class="target-tag-prefix">[{{ tagLabelFor(item.target_type) }}]</span>
              <span>{{ item.target_name || item.target_id }}</span>
              <span v-if="item.extra" class="target-tag-extra">({{ item.extra }})</span>
            </t-tag>
          </div>
        </div>

        <t-alert
          v-if="departments.length === 0 && !contactsLoading"
          theme="warning"
          :message="t('wecom.scope.noContactsHint')"
          class="scope-nocontacts-alert"
        />

        <!-- 双栏选择器：左栏企微部门树，右栏企微成员与本地用户 -->
        <div v-if="!readonly" class="picker-grid">
          <!-- 左栏：企业微信部门树 -->
          <div class="picker-pane">
            <div class="picker-pane__title">{{ t('wecom.scope.deptPaneTitle') }}</div>
            <div class="picker-pane__body">
              <div
                class="dept-row"
                :class="{ 'is-filtering': filterDeptId === 0 }"
                @click="selectFilterDept(0)"
              >
                <t-icon name="usergroup" size="15px" class="dept-row__icon" />
                <span class="dept-row__name">{{ t('wecom.scope.deptAllFilter') }}</span>
              </div>

              <div
                v-for="row in visibleDeptRows"
                :key="row.node.dept_id"
                class="dept-row"
                :class="{ 'is-filtering': filterDeptId === row.node.dept_id }"
                :style="{ paddingLeft: `${row.depth * 16 + 10}px` }"
                @click="selectFilterDept(row.node.dept_id)"
              >
                <button
                  v-if="row.hasChildren"
                  type="button"
                  class="dept-row__expand"
                  @click.stop="toggleExpandDept(row.node.dept_id)"
                >
                  <t-icon :name="row.expanded ? 'chevron-down' : 'chevron-right'" size="14px" />
                </button>
                <span v-else class="dept-row__expand-placeholder" />
                <t-icon name="folder" size="15px" class="dept-row__icon" />
                <span class="dept-row__name" :title="row.node.name">{{ row.node.name }}</span>
                <span v-if="row.node.member_count > 0" class="dept-row__count">
                  {{ row.node.member_count }}
                </span>
                <t-button
                  size="small"
                  :variant="isTargetSelected('wecom_dept', String(row.node.dept_id)) ? 'base' : 'outline'"
                  :theme="isTargetSelected('wecom_dept', String(row.node.dept_id)) ? 'primary' : 'default'"
                  class="dept-row__action"
                  @click.stop="toggleDeptTarget(row.node)"
                >
                  {{
                    isTargetSelected('wecom_dept', String(row.node.dept_id))
                      ? t('wecom.scope.addedBtn')
                      : t('wecom.scope.addDeptBtn')
                  }}
                </t-button>
              </div>
            </div>
          </div>

          <!-- 右栏：成员与本地用户检索 -->
          <div class="picker-pane">
            <div class="picker-pane__header-tabs">
              <div class="member-tabs">
                <button
                  type="button"
                  class="member-tab"
                  :class="{ 'is-active': activeMemberTab === 'wecom' }"
                  @click="activeMemberTab = 'wecom'"
                >
                  {{ t('wecom.scope.tabWeComMembers') }}
                </button>
                <button
                  type="button"
                  class="member-tab"
                  :class="{ 'is-active': activeMemberTab === 'local' }"
                  @click="activeMemberTab = 'local'"
                >
                  {{ t('wecom.scope.tabLocalUsers') }}
                </button>
              </div>
              <t-input
                v-model="memberQuery"
                clearable
                size="small"
                :placeholder="t('wecom.scope.searchPlaceholder')"
                class="member-search-input"
                @change="onSearchChange"
              >
                <template #prefix-icon><t-icon name="search" /></template>
              </t-input>
            </div>

            <div class="picker-pane__body">
              <t-loading :loading="contactsLoading" size="small">
                <template v-if="activeMemberTab === 'wecom'">
                  <div v-if="wecomMembers.length === 0" class="member-empty">
                    {{ t('common.noResult') }}
                  </div>
                  <div
                    v-for="m in wecomMembers"
                    :key="m.wecom_user_id"
                    class="member-row"
                    :class="{ 'is-selected': isTargetSelected('wecom_user', m.wecom_user_id) }"
                    @click="toggleWeComMemberTarget(m)"
                  >
                    <t-checkbox
                      :checked="isTargetSelected('wecom_user', m.wecom_user_id)"
                      @click.stop
                      @change="toggleWeComMemberTarget(m)"
                    />
                    <div class="member-row__info">
                      <div class="member-row__main">
                        <span class="member-row__name">{{ m.name || m.wecom_user_id }}</span>
                        <span class="member-row__uid">@{{ m.wecom_user_id }}</span>
                      </div>
                      <div v-if="m.department_names?.length || m.email" class="member-row__sub">
                        <span v-if="m.department_names?.length">{{ m.department_names.join(' / ') }}</span>
                        <span v-if="m.email">{{ m.email }}</span>
                      </div>
                    </div>
                  </div>
                </template>

                <template v-else>
                  <div v-if="localUsers.length === 0" class="member-empty">
                    {{ t('common.noResult') }}
                  </div>
                  <div
                    v-for="u in localUsers"
                    :key="u.id"
                    class="member-row"
                    :class="{ 'is-selected': isTargetSelected('local_user', u.id) }"
                    @click="toggleLocalUserTarget(u)"
                  >
                    <t-checkbox
                      :checked="isTargetSelected('local_user', u.id)"
                      @click.stop
                      @change="toggleLocalUserTarget(u)"
                    />
                    <div class="member-row__info">
                      <div class="member-row__main">
                        <span class="member-row__name">{{ u.username }}</span>
                      </div>
                      <div v-if="u.email" class="member-row__sub">
                        <span>{{ u.email }}</span>
                      </div>
                    </div>
                  </div>
                </template>
              </t-loading>
            </div>
          </div>
        </div>
      </div>
    </t-loading>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import {
  getAgentAccessScope,
  updateAgentAccessScope,
  getKBAccessScope,
  updateKBAccessScope,
  getWeComContactsTree,
  searchWeComContactsMembers,
  type ResourceScopeMode,
  type ResourceScopeTargetType,
  type ResourceScopeTargetView,
  type WeComDepartmentNode,
  type WeComMemberItem,
  type LocalUserItem,
} from '@/api/wecom'

const props = withDefaults(
  defineProps<{
    resourceType: 'agent' | 'knowledge_base'
    resourceId?: string
    readonly?: boolean
    active?: boolean
    draftMode?: ResourceScopeMode
    draftTargets?: ResourceScopeTargetView[]
  }>(),
  {
    resourceId: '',
    readonly: false,
    active: true,
    draftMode: 'all',
    draftTargets: () => [],
  },
)

const emit = defineEmits<{
  (e: 'update:draftMode', value: ResourceScopeMode): void
  (e: 'update:draftTargets', value: ResourceScopeTargetView[]): void
  (e: 'saved', mode: ResourceScopeMode): void
}>()

const { t } = useI18n()

const isServerBacked = computed(() => Boolean(props.resourceId && props.resourceId.trim() !== ''))

const loading = ref(false)
const saving = ref(false)
const contactsLoading = ref(false)

const localMode = ref<ResourceScopeMode>(props.draftMode || 'all')
const localTargets = ref<ResourceScopeTargetView[]>([...(props.draftTargets || [])])
const savedSnapshot = ref('')

const departments = ref<WeComDepartmentNode[]>([])
const expandedDepts = ref<Set<number>>(new Set())
const filterDeptId = ref<number>(0)
const activeMemberTab = ref<'wecom' | 'local'>('wecom')
const memberQuery = ref('')
const wecomMembers = ref<WeComMemberItem[]>([])
const localUsers = ref<LocalUserItem[]>([])

let searchTimer: ReturnType<typeof setTimeout> | null = null

function snapshotOf(mode: ResourceScopeMode, targets: ResourceScopeTargetView[]): string {
  const keys = targets
    .map((item) => `${item.target_type}:${item.target_id}`)
    .sort()
  return `${mode}|${keys.join(',')}`
}

const isDirty = computed(() => {
  if (!isServerBacked.value) return false
  return snapshotOf(localMode.value, localTargets.value) !== savedSnapshot.value
})

function syncDraftToParent() {
  if (!isServerBacked.value) {
    emit('update:draftMode', localMode.value)
    emit('update:draftTargets', [...localTargets.value])
  }
}

function setMode(mode: ResourceScopeMode) {
  localMode.value = mode
  syncDraftToParent()
  if (mode === 'restricted' && departments.value.length === 0 && wecomMembers.value.length === 0) {
    void loadContactsData()
  }
}

interface FlatDeptRow {
  node: WeComDepartmentNode
  depth: number
  hasChildren: boolean
  expanded: boolean
}

const visibleDeptRows = computed<FlatDeptRow[]>(() => {
  const rows: FlatDeptRow[] = []
  const walk = (nodes: WeComDepartmentNode[], depth: number) => {
    for (const n of nodes) {
      const hasChildren = Boolean(n.children && n.children.length > 0)
      const expanded = expandedDepts.value.has(n.dept_id)
      rows.push({ node: n, depth, hasChildren, expanded })
      if (hasChildren && expanded) {
        walk(n.children!, depth + 1)
      }
    }
  }
  walk(departments.value, 0)
  return rows
})

function toggleExpandDept(deptId: number) {
  const next = new Set(expandedDepts.value)
  if (next.has(deptId)) {
    next.delete(deptId)
  } else {
    next.add(deptId)
  }
  expandedDepts.value = next
}

function selectFilterDept(deptId: number) {
  filterDeptId.value = deptId
  void fetchMembers()
}

function isTargetSelected(type: ResourceScopeTargetType, id: string): boolean {
  return localTargets.value.some((item) => item.target_type === type && item.target_id === id)
}

function removeTarget(type: ResourceScopeTargetType, id: string) {
  localTargets.value = localTargets.value.filter(
    (item) => !(item.target_type === type && item.target_id === id),
  )
  syncDraftToParent()
}

function clearTargets() {
  localTargets.value = []
  syncDraftToParent()
}

function toggleDeptTarget(node: WeComDepartmentNode) {
  const id = String(node.dept_id)
  if (isTargetSelected('wecom_dept', id)) {
    removeTarget('wecom_dept', id)
  } else {
    localTargets.value = [
      ...localTargets.value,
      {
        target_type: 'wecom_dept',
        target_id: id,
        target_name: node.name,
      },
    ]
    syncDraftToParent()
  }
}

function toggleWeComMemberTarget(m: WeComMemberItem) {
  const id = m.wecom_user_id
  if (isTargetSelected('wecom_user', id)) {
    removeTarget('wecom_user', id)
  } else {
    localTargets.value = [
      ...localTargets.value,
      {
        target_type: 'wecom_user',
        target_id: id,
        target_name: m.name || id,
        extra: m.department_names?.[0] || m.alias || '',
      },
    ]
    syncDraftToParent()
  }
}

function toggleLocalUserTarget(u: LocalUserItem) {
  if (isTargetSelected('local_user', u.id)) {
    removeTarget('local_user', u.id)
  } else {
    localTargets.value = [
      ...localTargets.value,
      {
        target_type: 'local_user',
        target_id: u.id,
        target_name: u.username,
        extra: u.email,
      },
    ]
    syncDraftToParent()
  }
}

function tagThemeFor(type: ResourceScopeTargetType): 'primary' | 'success' | 'default' {
  if (type === 'wecom_dept') return 'primary'
  if (type === 'wecom_user') return 'success'
  return 'default'
}

function tagLabelFor(type: ResourceScopeTargetType): string {
  if (type === 'wecom_dept') return t('wecom.scope.tagDept')
  if (type === 'wecom_user') return t('wecom.scope.tagWeComUser')
  return t('wecom.scope.tagLocalUser')
}

async function loadScope() {
  if (!isServerBacked.value) {
    localMode.value = props.draftMode || 'all'
    localTargets.value = [...(props.draftTargets || [])]
    return
  }
  loading.value = true
  try {
    const resp =
      props.resourceType === 'agent'
        ? await getAgentAccessScope(props.resourceId!)
        : await getKBAccessScope(props.resourceId!)
    if (resp?.success && resp.data) {
      localMode.value = resp.data.scope_mode || 'all'
      localTargets.value = Array.isArray(resp.data.targets) ? resp.data.targets : []
      savedSnapshot.value = snapshotOf(localMode.value, localTargets.value)
      if (localMode.value === 'restricted') {
        void loadContactsData()
      }
    }
  } catch (err) {
    console.warn('[KDKnow] Failed to load resource access scope:', err)
  } finally {
    loading.value = false
  }
}

async function loadContactsData() {
  contactsLoading.value = true
  try {
    const [treeResp] = await Promise.all([getWeComContactsTree(), fetchMembers()])
    if (treeResp?.success && Array.isArray(treeResp.departments)) {
      departments.value = treeResp.departments
      const roots = new Set<number>()
      for (const root of treeResp.departments) {
        roots.add(root.dept_id)
      }
      expandedDepts.value = roots
    }
  } catch (err) {
    console.warn('[KDKnow] Failed to load WeCom contacts tree:', err)
  } finally {
    contactsLoading.value = false
  }
}

async function fetchMembers() {
  contactsLoading.value = true
  try {
    const resp = await searchWeComContactsMembers({
      q: memberQuery.value.trim() || undefined,
      dept_id: filterDeptId.value > 0 ? filterDeptId.value : undefined,
      limit: 200,
      include_local: true,
    })
    if (resp?.success) {
      wecomMembers.value = Array.isArray(resp.members) ? resp.members : []
      localUsers.value = Array.isArray(resp.local_users) ? resp.local_users : []
      if (wecomMembers.value.length === 0 && localUsers.value.length > 0 && departments.value.length === 0) {
        activeMemberTab.value = 'local'
      }
    }
  } catch (err) {
    console.warn('[KDKnow] Failed to search WeCom contacts members:', err)
  } finally {
    contactsLoading.value = false
  }
}

function onSearchChange() {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    void fetchMembers()
  }, 220)
}

async function saveScope(silent = false): Promise<boolean> {
  if (!isServerBacked.value || props.readonly) return true
  saving.value = true
  try {
    const payload = {
      scope_mode: localMode.value,
      targets:
        localMode.value === 'restricted'
          ? localTargets.value.map((item) => ({
              target_type: item.target_type,
              target_id: item.target_id,
            }))
          : [],
    }
    const resp =
      props.resourceType === 'agent'
        ? await updateAgentAccessScope(props.resourceId!, payload)
        : await updateKBAccessScope(props.resourceId!, payload)
    if (resp?.success && resp.data) {
      localMode.value = resp.data.scope_mode
      localTargets.value = resp.data.targets || []
      savedSnapshot.value = snapshotOf(localMode.value, localTargets.value)
      if (!silent) {
        MessagePlugin.success(t('wecom.scope.saveSuccess'))
      }
      emit('saved', localMode.value)
      return true
    }
    if (!silent) {
      MessagePlugin.error(t('wecom.scope.saveFailed'))
    }
    return false
  } catch (err: any) {
    if (!silent) {
      MessagePlugin.error(err?.message || t('wecom.scope.saveFailed'))
    }
    return false
  } finally {
    saving.value = false
  }
}

watch(
  () => [props.resourceId, props.active],
  ([newId, isActive]) => {
    if (isActive && newId) {
      void loadScope()
    }
  },
)

onMounted(() => {
  if (props.active) {
    void loadScope()
    if (!isServerBacked.value && localMode.value === 'restricted') {
      void loadContactsData()
    }
  }
})

defineExpose({
  saveScope,
  isDirty,
})
</script>

<style scoped lang="less">
.wecom-scope-picker {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.scope-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--td-component-stroke);

  &__text {
    h3 {
      margin: 0 0 6px;
      font-size: var(--app-text-xl);
      font-weight: 600;
      color: var(--td-text-color-primary);
    }

    p {
      margin: 0;
      font-size: var(--app-text-md);
      color: var(--td-text-color-secondary);
      line-height: 1.5;
    }
  }
}

.scope-mode-cards {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;

  @media (max-width: 720px) {
    grid-template-columns: 1fr;
  }
}

.scope-mode-card {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 14px 16px;
  border: 1px solid var(--td-component-border);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  cursor: pointer;
  transition: border-color var(--app-motion-fast) ease, background-color var(--app-motion-fast) ease;

  &:hover:not(.is-disabled) {
    border-color: var(--td-brand-color);
  }

  &.is-active {
    border-color: var(--td-brand-color);
    background: var(--td-brand-color-light);
  }

  &.is-disabled {
    cursor: not-allowed;
    opacity: 0.7;
  }

  &__body {
    flex: 1;
    min-width: 0;
  }

  &__title {
    font-size: var(--app-text-base);
    font-weight: 600;
    color: var(--td-text-color-primary);
    margin-bottom: 4px;
  }

  &__desc {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
    line-height: 1.5;
  }
}

.scope-restricted-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.selected-bar {
  padding: 12px 14px;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-secondarycontainer);

  &__header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 8px;
  }

  &__title {
    font-size: var(--app-text-md);
    font-weight: 600;
    color: var(--td-text-color-primary);
  }

  &__empty {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-placeholder);
  }

  &__tags {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
}

.target-tag-prefix {
  margin-right: 4px;
  font-weight: 600;
}

.target-tag-extra {
  margin-left: 4px;
  opacity: 0.75;
}

.picker-grid {
  display: grid;
  grid-template-columns: 280px minmax(0, 1fr);
  gap: 12px;
  height: 360px;

  @media (max-width: 780px) {
    grid-template-columns: 1fr;
    height: auto;
  }
}

.picker-pane {
  display: flex;
  flex-direction: column;
  border: 1px solid var(--td-component-stroke);
  border-radius: var(--app-radius-md);
  background: var(--td-bg-color-container);
  overflow: hidden;

  &__title {
    padding: 10px 12px;
    font-size: var(--app-text-md);
    font-weight: 600;
    border-bottom: 1px solid var(--td-component-stroke);
    background: var(--td-bg-color-secondarycontainer);
  }

  &__header-tabs {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 8px 10px;
    border-bottom: 1px solid var(--td-component-stroke);
    background: var(--td-bg-color-secondarycontainer);
  }

  &__body {
    flex: 1;
    overflow-y: auto;
    padding: 6px;
  }
}

.dept-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  border-radius: var(--app-radius-sm);
  cursor: pointer;
  font-size: var(--app-text-md);

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &.is-filtering {
    background: var(--td-brand-color-light);
    color: var(--td-brand-color);
    font-weight: 500;
  }

  &__expand {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 18px;
    height: 18px;
    padding: 0;
    border: none;
    background: transparent;
    cursor: pointer;
    color: var(--td-text-color-secondary);
  }

  &__expand-placeholder {
    width: 18px;
    flex-shrink: 0;
  }

  &__icon {
    flex-shrink: 0;
    color: var(--td-text-color-secondary);
  }

  &__name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__count {
    font-size: var(--app-text-xs);
    color: var(--td-text-color-placeholder);
    padding: 0 4px;
  }

  &__action {
    flex-shrink: 0;
  }
}

.member-tabs {
  display: flex;
  gap: 6px;
}

.member-tab {
  padding: 4px 10px;
  border-radius: var(--app-radius-sm);
  border: 1px solid transparent;
  background: transparent;
  font-size: var(--app-text-sm);
  cursor: pointer;
  color: var(--td-text-color-secondary);

  &.is-active {
    background: var(--td-bg-color-container);
    border-color: var(--td-component-stroke);
    color: var(--td-brand-color);
    font-weight: 600;
  }
}

.member-empty {
  padding: 36px 12px;
  text-align: center;
  font-size: var(--app-text-md);
  color: var(--td-text-color-placeholder);
}

.member-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: var(--app-radius-sm);
  cursor: pointer;

  &:hover {
    background: var(--td-bg-color-container-hover);
  }

  &.is-selected {
    background: var(--td-brand-color-light);
  }

  &__info {
    flex: 1;
    min-width: 0;
  }

  &__main {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: var(--app-text-md);
  }

  &__name {
    font-weight: 500;
    color: var(--td-text-color-primary);
  }

  &__uid {
    font-size: var(--app-text-sm);
    color: var(--td-text-color-placeholder);
  }

  &__sub {
    display: flex;
    gap: 10px;
    font-size: var(--app-text-sm);
    color: var(--td-text-color-secondary);
    margin-top: 2px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
