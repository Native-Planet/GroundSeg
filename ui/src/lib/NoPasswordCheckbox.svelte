<script>
  export let checked = false
  export let disabled = false
</script>

<label>
  <input type="checkbox" bind:checked {disabled} />
  No password
</label>

<style>
  label {
    display: flex;
    align-items: center;
    gap: 12px;
    width: fit-content;
    margin-top: 16px;
    font: 300 20px Inter, sans-serif;
    color: var(--text-color);
    cursor: pointer;
  }
  input {
    width: 22px;
    height: 22px;
    margin: 0;
    accent-color: var(--btn-primary);
    cursor: inherit;
  }
</style>
