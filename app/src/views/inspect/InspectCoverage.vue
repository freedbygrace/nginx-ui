<script setup lang="ts">
import type { InspectApplyResult, InspectFileLog, InspectFileState, InspectSnippets, InspectStatus } from '@/api/inspect'
import { DownOutlined, ReloadOutlined } from '@antdv-next/icons'
import inspect from '@/api/inspect'
import { useReadOnly } from '@/composables/useReadOnly'
import CodeBlock from '@/views/preference/components/NginxHostSetup/CodeBlock.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'

type Tab = 'sites' | 'streams'

const { isReadOnly } = useReadOnly()
const { message, notification } = useGlobalApp()

const tab = ref<Tab>('sites')
const status = ref<InspectStatus | null>(null)
const files = ref<Record<Tab, InspectFileState[]>>({ sites: [], streams: [] })
const snippets = ref<InspectSnippets | null>(null)
const selected = ref<string[]>([])
const search = ref('')
const isLoading = ref(false)
const isApplying = ref(false)
/** Whether nginx.conf gives servers without their own access_log files. */
const fileLogEnabled = ref<boolean | null>(null)
const isSwitchingFileLog = ref(false)

async function load() {
  isLoading.value = true
  try {
    const [s, sites, streams, snip] = await Promise.all([
      inspect.getStatus(),
      inspect.getSites(),
      inspect.getStreams().catch(() => ({ data: [] as InspectFileState[] })),
      inspect.getSnippets().catch(() => null),
    ])
    inspect.getFileLog().then(r => {
      fileLogEnabled.value = r.enabled
    }).catch(() => {
      fileLogEnabled.value = null
    })
    status.value = s
    files.value = { sites: sites.data ?? [], streams: streams.data ?? [] }
    snippets.value = snip
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

onMounted(load)
watch(tab, () => {
  selected.value = []
})

const visible = computed(() => {
  const term = search.value.trim().toLowerCase()
  const list = files.value[tab.value]
  return term
    ? list.filter(f => f.name.toLowerCase().includes(term))
    : list
})

const counts = computed(() => {
  const list = files.value[tab.value]
  return {
    all: list.filter(f => f.inspected === 'all').length,
    total: list.length,
  }
})

async function apply(add: string[], remove: string[]) {
  if (!add.length && !remove.length)
    return
  isApplying.value = true
  try {
    const res = tab.value === 'sites'
      ? await inspect.applySites(add, remove)
      : await inspect.applyStreams(add, remove)
    report(res.results ?? [])
    selected.value = []
    await load()
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isApplying.value = false
  }
}

async function setFileLog(names: string[], off: boolean) {
  if (!names.length)
    return
  isApplying.value = true
  try {
    const res = tab.value === 'sites'
      ? await inspect.setSitesFileLog(names, off)
      : await inspect.setStreamsFileLog(names, off)
    report(res.results ?? [])
    selected.value = []
    await load()
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isApplying.value = false
  }
}

async function switchFileLog(on: boolean) {
  isSwitchingFileLog.value = true
  try {
    const res = await inspect.setFileLog(on)
    fileLogEnabled.value = res.enabled
    message.success(on
      ? $gettext('Sites and streams without a setting of their own write access log files again')
      : $gettext('Sites and streams without a setting of their own no longer write access log files'))
    await load()
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isSwitchingFileLog.value = false
  }
}

const fileLogMenu = computed(() => ({
  items: [
    {
      key: 'off',
      label: $gettext('No log file for selected'),
    },
    {
      key: 'default',
      label: $gettext('Default log file for selected'),
    },
  ],
  onClick: ({ key }: { key: string | number }) => setFileLog(selected.value, key === 'off'),
}))

function fileLogOptions(state: InspectFileLog | undefined) {
  const options = [
    {
      value: 'default',
      label: $gettext('Default'),
    },
    {
      value: 'off',
      label: $gettext('Off'),
    },
  ]
  if (state === 'own') {
    options.push({
      value: 'own',
      label: $gettext('Own'),
    })
  }
  if (state === 'mixed') {
    options.push({
      value: 'mixed',
      label: $gettext('Mixed'),
    })
  }
  return options
}

function report(results: InspectApplyResult[]) {
  const failed = results.filter(r => !r.success)
  if (!failed.length) {
    message.success($ngettext('%{n} file updated', '%{n} files updated', results.length, {
      n: String(results.length),
    }))
    return
  }
  notification.error({
    title: $ngettext('%{n} file could not be changed', '%{n} files could not be changed', failed.length, {
      n: String(failed.length),
    }),
    description: failed.map(r => `${r.name}: ${r.error}`).join('\n'),
    duration: 0,
  })
}

function stateTag(state: InspectFileState['inspected']) {
  switch (state) {
    case 'all':
      return {
        color: 'success',
        label: $gettext('Inspected'),
      }
    case 'some':
      return {
        color: 'warning',
        label: $gettext('Partly inspected'),
      }
    default:
      return {
        color: 'default',
        label: $gettext('Not inspected'),
      }
  }
}

const columns = computed(() => [
  {
    title: $gettext('Name'),
    key: 'name',
    ellipsis: true,
  },
  {
    title: $gettext('Inspection'),
    key: 'inspected',
    width: 160,
  },
  {
    title: $gettext('On'),
    key: 'toggle',
    width: 80,
  },
  {
    title: $gettext('Log file'),
    key: 'file_log',
    width: 130,
  },
])

const rowSelection = computed(() => isReadOnly.value
  ? undefined
  : {
      selectedRowKeys: selected.value,
      onChange: (keys: (string | number)[]) => {
        selected.value = keys.map(String)
      },
    })

const tabItems = computed(() => [
  {
    key: 'sites',
    label: $gettext('Sites'),
  },
  {
    key: 'streams',
    label: $gettext('Streams'),
    disabled: snippets.value
      ? !snippets.value.capabilities.stream
      : false,
  },
])
</script>

<template>
  <div>
    <InspectStatusAlert v-if="status && !status.enabled" :status="status" />
    <ACard size="small" :title="$gettext('Coverage')">
      <template #extra>
        <AButton :loading="isLoading" :aria-label="$gettext('Reload')" @click="load">
          <template #icon>
            <ReloadOutlined />
          </template>
        </AButton>
      </template>

      <ATypographyParagraph type="secondary">
        {{ $gettext('Turning inspection on adds a syslog access_log to every server block of the file; the log format is installed in nginx.conf the first time. Existing logs are kept. Nginx is tested before each change and the change is undone when the test fails.') }}
      </ATypographyParagraph>

      <AFlex v-if="fileLogEnabled !== null" align="center" gap="small" wrap class="mb-2">
        <ASwitch
          :checked="fileLogEnabled"
          :loading="isSwitchingFileLog"
          :disabled="isReadOnly || isApplying"
          :aria-label="$gettext('Write access log files')"
          @change="(on: unknown) => switchFileLog(!!on)"
        />
        <span>{{ $gettext('Write access log files') }}</span>
        <span class="text-gray-500 dark:text-gray-400">
          {{ $gettext('For every site and stream set to Default, from nginx.conf. Inspection does not need them; the log viewer and tools such as fail2ban do.') }}
        </span>
      </AFlex>

      <ATabs v-model:active-key="tab" :items="tabItems" />

      <AFlex wrap gap="small" align="center" class="mb-4">
        <AInputSearch v-model:value="search" class="w-full md:w-72" allow-clear :placeholder="$gettext('Search by name')" />
        <span class="text-gray-500 dark:text-gray-400">
          {{ $gettext('%{n} of %{total} inspected', { n: String(counts.all), total: String(counts.total) }) }}
        </span>
        <div class="flex-1" />
        <template v-if="!isReadOnly">
          <AButton type="primary" :disabled="!selected.length" :loading="isApplying" @click="apply(selected, [])">
            {{ $gettext('Inspect selected') }}
          </AButton>
          <AButton :disabled="!selected.length" :loading="isApplying" @click="apply([], selected)">
            {{ $gettext('Stop inspecting selected') }}
          </AButton>
          <ADropdown :menu="fileLogMenu" :disabled="!selected.length || isApplying">
            <AButton>
              {{ $gettext('Log files') }}
              <DownOutlined />
            </AButton>
          </ADropdown>
        </template>
      </AFlex>

      <ATable
        size="small"
        :columns="columns"
        :data-source="visible"
        :loading="isLoading"
        :row-selection="rowSelection"
        :pagination="{ pageSize: 50, hideOnSinglePage: true, showSizeChanger: false }"
        row-key="name"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'name'">
            {{ record.name }}
            <div v-if="record.error" class="text-xs text-red-600 dark:text-red-400">
              {{ record.error }}
            </div>
          </template>
          <template v-else-if="column.key === 'inspected'">
            <ATag :color="stateTag(record.inspected).color">
              {{ stateTag(record.inspected).label }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'toggle'">
            <ASwitch
              size="small"
              :checked="record.inspected === 'all'"
              :disabled="isReadOnly || isApplying || !!record.error"
              :aria-label="$gettext('Inspect %{name}', { name: record.name })"
              @change="(on: unknown) => on ? apply([record.name], []) : apply([], [record.name])"
            />
          </template>
          <template v-else-if="column.key === 'file_log'">
            <ASelect
              v-if="record.file_log"
              size="small"
              class="w-full"
              :value="record.file_log"
              :options="fileLogOptions(record.file_log)"
              :disabled="isReadOnly || isApplying"
              :aria-label="$gettext('Log file of %{name}', { name: record.name })"
              @change="(v: unknown) => (v === 'off' || v === 'default') && setFileLog([record.name], v === 'off')"
            />
          </template>
        </template>
      </ATable>

      <ACollapse
        v-if="snippets"
        class="mt-4"
        :items="[{ key: 'manual', label: $gettext('Configure nginx by hand') }]"
      >
        <template #contentRender>
          <p>{{ $gettext('For configuration Nginx UI does not manage, add the format to the http block of nginx.conf and the access_log to the server blocks:') }}</p>
          <CodeBlock :code="snippets.http_format" title="nginx.conf" />
          <CodeBlock class="mt-2" :code="snippets.http_access_log" :title="$gettext('Server block')" />
          <template v-if="snippets.stream_format">
            <p class="mt-4">
              {{ $gettext('Streams take a format of their own in the stream block:') }}
            </p>
            <CodeBlock :code="snippets.stream_format" title="nginx.conf" />
            <CodeBlock class="mt-2" :code="snippets.stream_access_log" :title="$gettext('Stream server block')" />
          </template>
        </template>
      </ACollapse>
    </ACard>
  </div>
</template>
