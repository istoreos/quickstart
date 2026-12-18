import {ref} from 'vue'

// DESIGN ONLY: one inventory for the RAID tab and the unified device list.
export type RaidArrayStatus='healthy'|'degraded'|'syncing'
export type RaidDesignPartition={id:string;size:number;kind:'files'|'apps'|'hosts';fs:string;mount?:string}
export type RaidDesignArray={id:string;level:string;size:number;used:number;members:string[];expectedMembers:number;mount:string;status:RaidArrayStatus;progress:number;storageMode:'empty'|'legacy-direct'|'partitioned';partitionCount:number;freeGiB:number;formattedPartitions:number[];partitions?:RaidDesignPartition[]}

export const raidDesignArrays=ref<RaidDesignArray[]>([
  {id:'md0',level:'raid1',size:1024,used:0,members:['sdd','sde'],expectedMembers:2,mount:'',status:'healthy',progress:100,storageMode:'empty',partitionCount:0,freeGiB:0,formattedPartitions:[]},
  {id:'md1',level:'raid1',size:16,used:1.5,members:['sdx','sdy'],expectedMembers:2,mount:'/mnt/data_md1',status:'healthy',progress:100,storageMode:'legacy-direct',partitionCount:0,freeGiB:0,formattedPartitions:[]},
])
