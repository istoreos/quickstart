// getRandomValues is available on HTTP LAN origins as well as HTTPS.
// randomUUID is secure-context only; keys must never fall back to Math.random.
export function storageRandomID():string {
 return Array.from(crypto.getRandomValues(new Uint8Array(16)),n=>n.toString(16).padStart(2,'0')).join('')
}
