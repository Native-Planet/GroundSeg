<script>
  import { page } from '$app/state'
  import { loadSession } from '#lib/stores/gs-crypto.js'
  import { wsPort, exportUrbitShip, exportUrbitBucket } from '#lib/stores/websocket.js'
  import { structure } from '#lib/stores/data.js'
  import Modal from '#lib/Modal.svelte'

  let { patp, isOpen } = $props()
  let error = $state('')
  let transition = $derived($structure?.urbits?.[patp]?.transition || {})
  let exports = $derived([
    { label: 'Ship', container: patp, state: transition.exportShip, progress: transition.shipCompressed, prepare: exportUrbitShip },
    { label: 'Storage', container: 'rustfs_' + patp, state: transition.exportBucket, progress: transition.bucketCompressed, prepare: exportUrbitBucket }
  ])

  async function handleExport(item) {
    const session = await loadSession()
    if (!session?.token || !session.id) {
      error = 'Sign in to the GroundSeg dashboard to export.'
      return
    }
    error = ''
    if (item.state !== 'ready') {
      item.prepare(patp)
      return
    }
    const url = new URL(page.url.origin)
    url.hostname = process.env.GS_CUSTOM_HOSTNAME || page.url.hostname
    url.port = $wsPort
    url.pathname = '/export/' + encodeURIComponent(item.container)
    const form = document.createElement('form')
    form.method = 'post'
    form.action = url.href
    form.target = '_blank'
    form.rel = 'noopener'
    for (const [name, value] of Object.entries(session)) {
      const input = document.createElement('input')
      input.type = 'hidden'
      input.name = name
      input.value = value
      form.append(input)
    }
    document.body.append(form)
    form.submit()
    form.remove()
  }
</script>

<Modal>
  {#if isOpen}
    <div class="wrapper">
      <div class="header">Export <strong>{patp}</strong></div>
      {#each exports as item (item.container)}
        <div class="name">{item.label}</div>
        {#if item.container === patp && !item.state}
          <p>Exporting stops the ship and leaves it offline for transfer.</p>
        {/if}
        <button
          disabled={item.state === 'stopping' || item.state === 'compressing'}
          onclick={() => handleExport(item)}>
          {#if item.state === 'ready'}
            Download {item.label} ZIP
          {:else if item.state === 'compressing'}
            Compressing {item.progress || 0}%
          {:else if item.state === 'stopping'}
            Stopping Ship
          {:else}
            Export {item.label}
          {/if}
        </button>
        {#if item.state === 'ready'}
          <p>Download available for one hour after preparation.</p>
        {:else if item.state?.startsWith('error: ')}
          <p role="alert">{item.state.slice(7)}</p>
        {/if}
      {/each}
      {#if error}<p role="alert">{error}</p>{/if}
    </div>
  {/if}
</Modal>

<style>
  .wrapper {
    padding: 32px;
  }
  .header {
    color: #000;
    leading-trim: both;
    text-edge: cap;
    font-family: Inter;
    font-size: 24px;
    font-style: normal;
    font-weight: 300;
    line-height: 48px; /* 200% */
    letter-spacing: -1.44px;
  }
  .name {
    color: var(--text-color, #313933);
    leading-trim: both;
    text-edge: cap;
    font-family: Inter;
    font-size: 24px;
    font-style: normal;
    font-weight: 300;
    line-height: 42px; /* 133.333% */
    letter-spacing: -1.44px;
    max-width: 460px;
    margin: 32px 0 16px 0;
  }
  button {
    display: inline-flex;
    padding: 24px 48px;
    justify-content: center;
    align-items: center;
    gap: 8px;
    background: #000;
    border-radius: 16px;
    color: #FFF;
    text-align: center;
    leading-trim: both;
    text-edge: cap;
    font-family: Inter;
    font-size: 24px;
    font-style: normal;
    font-weight: 300;
    line-height: 32px; /* 133.333% */
    letter-spacing: -1.44px;
    cursor: pointer;
    height: 65px;
  }
  button:disabled {
    opacity: .6;
    pointer-events:none;
  }
</style>
