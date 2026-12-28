<script setup>
import { computed, ref, onMounted, watch } from 'vue'
import { call } from '../core/engine.js'

const config = ref({ solanaUrl: '', zenonUrl: '', solProgram: '' })
const probe = ref(null)
const program = computed(() => probe.value?.solana?.program)
const busy = ref(false)
const error = ref('')
const dirty = ref(false)
let request = 0
watch(config, () => {
  request++
  probe.value = null
  dirty.value = true
  error.value = ''
}, { deep: true, flush: 'sync' })

const emit = defineEmits(['changed'])

onMounted(async () => {
  busy.value = true
  try {
    config.value = await call('config.get')
    dirty.value = false
    await check()
  } catch {
    error.value = 'Could not load node settings.'
  } finally {
    busy.value = false
  }
})

async function save() {
  busy.value = true
  error.value = ''
  try {
    config.value = await call('config.set', { ...config.value })
    dirty.value = false
    emit('changed', config.value)
    await check()
  } catch (e) {
    error.value = String(e.message ?? e)
  } finally {
    busy.value = false
  }
}

async function check() {
  if (dirty.value) return
  const current = ++request
  probe.value = null
  busy.value = true
  error.value = ''
  try {
    const result = await call('config.check')
    if (current === request) probe.value = result
  } catch {
    if (current === request) error.value = 'Could not check the saved nodes.'
  } finally {
    busy.value = false
  }
}

defineExpose({ config, check })
</script>

<template>
  <section class="border border-line rounded bg-panel p-4 space-y-3">
    <header class="flex items-baseline justify-between">
      <h2 class="text-fg">Nodes</h2>
      <button class="text-[11px] text-dim hover:text-fg" :disabled="busy || dirty" @click="check">
        {{ busy ? 'checking…' : 'check' }}
      </button>
    </header>

    <p class="text-dim text-[12px]">
      Verifying the counterparty's contract is the one check where a dishonest answer costs money, so
      both nodes are yours to choose. The Zenon URL is
      <span class="text-fg">HTTP JSON-RPC on 35997</span> — not the WebSocket port on 35998 that Syrius
      and znn-cli use. Same node, different endpoint.
    </p>

    <fieldset :disabled="busy" class="space-y-3 min-w-0">
      <label class="block">
        <span class="text-dim text-[11px] uppercase tracking-wider">Solana RPC</span>
        <input v-model="config.solanaUrl" class="w-full bg-panel-2 border border-line rounded px-2 py-1.5 mt-1" />
      </label>
      <label class="block">
        <span class="text-dim text-[11px] uppercase tracking-wider">Zenon node</span>
        <input v-model="config.zenonUrl" class="w-full bg-panel-2 border border-line rounded px-2 py-1.5 mt-1" />
      </label>
      <label class="block">
        <span class="text-dim text-[11px] uppercase tracking-wider">Swap program</span>
        <input id="solzen-program" v-model="config.solProgram" class="w-full bg-panel-2 border border-line rounded px-2 py-1.5 mt-1" />
      </label>

      <button class="border border-accent/40 text-accent rounded px-3 py-1.5 hover:bg-accent/10" @click="save">
        Save
      </button>
    </fieldset>
    <p v-if="dirty" class="text-dim text-[12px]">Save to check the new settings.</p>

    <p v-if="error" class="text-bad text-[12px]">{{ error }}</p>

    <dl v-if="probe" class="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-1 text-[12px] pt-2 border-t border-line">
      <dt class="text-dim">Solana</dt>
      <dd :class="probe.solana?.ok ? 'text-good' : 'text-bad'">
        <template v-if="probe.solana?.ok">
          v{{ probe.solana.version }}
          <span v-if="!probe.solana.program?.ok" class="text-bad">· {{ probe.solana.program?.error }}</span>
        </template>
        <template v-else>{{ probe.solana?.error }}</template>
      </dd>
      <dt class="text-dim">Zenon</dt>
      <dd :class="probe.zenon?.ok ? 'text-good' : 'text-bad'">
        <template v-if="probe.zenon?.ok">
          chain {{ probe.zenon.chainIdentifier }} · momentum {{ probe.zenon.height }}
        </template>
        <template v-else>{{ probe.zenon?.error }}</template>
      </dd>
    </dl>
    <div v-if="program?.ok" class="space-y-1 text-[12px] [overflow-wrap:anywhere]" aria-live="polite">
      <p :class="{'text-bad': !program.codeMatches}">
        {{ program.codeMatches ? 'Bytes match the Solzen test build.' : 'Bytes differ from the Solzen test build.' }}
      </p>
      <p v-if="program.upgradeable" class="text-bad">Upgrade authority present · {{ program.authority }}</p>
      <p v-else>No upgrade authority in this snapshot.</p>
      <p v-if="program.deploymentStatus === 'matched'">Matches the build pins at this slot.</p>
      <p v-else-if="program.deploymentStatus === 'rejected'" class="text-bad">
        Build check failed · {{ program.deploymentProblem }}
      </p>
      <p v-else>No cluster and program binding in this build.</p>
      <p>RPC observation only. Confirm independently before use.</p>
      <p v-if="program.expectedAddress">Expected program · {{ program.expectedAddress }}</p>
      <p v-if="program.expectedGenesis">Expected genesis · {{ program.expectedGenesis }}</p>
      <p>Program · {{ program.address }}</p>
      <p>Genesis · {{ program.genesis }}</p>
      <p>Finalized slot · {{ program.slot }}</p>
      <details>
        <summary class="cursor-pointer">Loader and program bytes</summary>
        <p>Loader · {{ program.owner }}</p>
        <p v-if="program.programData">ProgramData · {{ program.programData }} · deployed at slot {{ program.deploymentSlot }}</p>
        <p v-else>Legacy loader · diagnostic only</p>
        <p>Allocated code · {{ program.codeBytes }} bytes</p>
        <p>SHA-256 · {{ program.codeSha256 }}</p>
        <p>Test build · {{ program.referenceSha256 }}</p>
      </details>
    </div>
  </section>
</template>
