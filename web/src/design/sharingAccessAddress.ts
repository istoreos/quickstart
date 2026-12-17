export type SharingNetworkSnapshot={lanIpv4addr?:string;brLanIpv4addr?:string;lan?:{ipv4addr?:string};ipv4addr?:string;lanInterface?:string;defaultInterface?:string;interfaces?:NetworkInterfaceStatusItem[]}

export function sharingAccessAddress(network:SharingNetworkSnapshot|undefined,webdavPort=8888){
  const interfaces=network?.interfaces||[]
  const brLan=interfaces.find(item=>item.ipv4Addr&&(item.portName==='br-lan'||item.deviceNames?.includes('br-lan')))
  const otherLan=interfaces.find(item=>item.ipv4Addr&&(item.firewallType==='lan'||item.name==='lan'||item.name?.startsWith('lan')))
  const interfaceLan=brLan||otherLan
  const lan=String(interfaceLan?.ipv4Addr||network?.lanIpv4addr||network?.brLanIpv4addr||network?.lan?.ipv4addr||'')
  const wan=String(network?.ipv4addr||'')
  const host=lan||wan||'quickstart.local'
  const source=lan?`${interfaceLan?.portName||interfaceLan?.name||network?.lanInterface||'br-lan'} · LAN 地址`:wan?`${network?.defaultInterface||'wan'} · 回退地址`:'本地主机名'
  return {host,source,smbRoot:`\\\\${host}\\`,webdavRoot:`http://${host}:${webdavPort}/`}
}
