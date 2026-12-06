// getRandomValues is available on HTTP origins too; randomUUID requires a secure context.
export function sessionID():string {
 const bytes=new Uint8Array(20);
 globalThis.crypto.getRandomValues(bytes);
 return Array.from(bytes,b=>b.toString(16).padStart(2,'0')).join('');
}
