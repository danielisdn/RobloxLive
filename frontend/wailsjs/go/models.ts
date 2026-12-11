export namespace config {
	
	export class Video {
	    width: number;
	    height: number;
	    fps: number;
	    bitrateKbps: number;
	    encoder: string;
	    source: string;
	    monitorIdx: number;
	    audioKbps: number;
	    systemAudio: boolean;
	    systemVol: number;
	    mic: boolean;
	    micVol: number;
	
	    static createFrom(source: any = {}) {
	        return new Video(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.width = source["width"];
	        this.height = source["height"];
	        this.fps = source["fps"];
	        this.bitrateKbps = source["bitrateKbps"];
	        this.encoder = source["encoder"];
	        this.source = source["source"];
	        this.monitorIdx = source["monitorIdx"];
	        this.audioKbps = source["audioKbps"];
	        this.systemAudio = source["systemAudio"];
	        this.systemVol = source["systemVol"];
	        this.mic = source["mic"];
	        this.micVol = source["micVol"];
	    }
	}
	export class ThumbStyle {
	    text: string;
	    x: number;
	    y: number;
	    size: number;
	    color: string;
	    strokeColor: string;
	    stroke: number;
	    fontFile: string;
	
	    static createFrom(source: any = {}) {
	        return new ThumbStyle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.size = source["size"];
	        this.color = source["color"];
	        this.strokeColor = source["strokeColor"];
	        this.stroke = source["stroke"];
	        this.fontFile = source["fontFile"];
	    }
	}
	export class PlatformCfg {
	    enabled: boolean;
	    mode: string;
	    server: string;
	    channelId?: string;
	    channelTitle?: string;
	    clientFile?: string;
	    streamId?: string;
	    playlistId?: string;
	    privacy?: string;
	    publicAfter: boolean;
	    madeForKids: boolean;
	    latency?: string;
	    enableDvr: boolean;
	    categoryId?: string;
	    useLastFromChannel: boolean;
	    appId?: string;
	    pageId?: string;
	    pageName?: string;
	
	    static createFrom(source: any = {}) {
	        return new PlatformCfg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.mode = source["mode"];
	        this.server = source["server"];
	        this.channelId = source["channelId"];
	        this.channelTitle = source["channelTitle"];
	        this.clientFile = source["clientFile"];
	        this.streamId = source["streamId"];
	        this.playlistId = source["playlistId"];
	        this.privacy = source["privacy"];
	        this.publicAfter = source["publicAfter"];
	        this.madeForKids = source["madeForKids"];
	        this.latency = source["latency"];
	        this.enableDvr = source["enableDvr"];
	        this.categoryId = source["categoryId"];
	        this.useLastFromChannel = source["useLastFromChannel"];
	        this.appId = source["appId"];
	        this.pageId = source["pageId"];
	        this.pageName = source["pageName"];
	    }
	}
	export class Config {
	    platforms: Record<string, PlatformCfg>;
	    gameUrl: string;
	    placeId: string;
	    gameName: string;
	    launcherPath: string;
	    titleTemplate: string;
	    descTemplate: string;
	    tags: string[];
	    lastEpisode: number;
	    thumbBase: string;
	    thumbStyle: ThumbStyle;
	    video: Video;
	    countdown: number;
	    closeRobloxOnEnd: boolean;
	    setupDone: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platforms = this.convertValues(source["platforms"], PlatformCfg, true);
	        this.gameUrl = source["gameUrl"];
	        this.placeId = source["placeId"];
	        this.gameName = source["gameName"];
	        this.launcherPath = source["launcherPath"];
	        this.titleTemplate = source["titleTemplate"];
	        this.descTemplate = source["descTemplate"];
	        this.tags = source["tags"];
	        this.lastEpisode = source["lastEpisode"];
	        this.thumbBase = source["thumbBase"];
	        this.thumbStyle = this.convertValues(source["thumbStyle"], ThumbStyle);
	        this.video = this.convertValues(source["video"], Video);
	        this.countdown = source["countdown"];
	        this.closeRobloxOnEnd = source["closeRobloxOnEnd"];
	        this.setupDone = source["setupDone"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	

}

export namespace main {
	
	export class CheckResult {
	    name: string;
	    ok: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new CheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ok = source["ok"];
	        this.detail = source["detail"];
	    }
	}
	export class GameInfo {
	    placeId: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new GameInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.placeId = source["placeId"];
	        this.name = source["name"];
	    }
	}
	export class PlatformInfo {
	    id: string;
	    hasKey: boolean;
	    connected: boolean;
	    hasSecret: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlatformInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.hasKey = source["hasKey"];
	        this.connected = source["connected"];
	        this.hasSecret = source["hasSecret"];
	    }
	}
	export class ReadyPlatform {
	    id: string;
	    mode: string;
	    ok: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new ReadyPlatform(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.mode = source["mode"];
	        this.ok = source["ok"];
	        this.detail = source["detail"];
	    }
	}
	export class Ready {
	    episode: number;
	    title: string;
	    description: string;
	    thumb: string;
	    platforms: ReadyPlatform[];
	    warnings: string[];
	    canLive: boolean;
	    fromChannel: Record<string, number>;
	    game: string;
	    extra: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Ready(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.episode = source["episode"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.thumb = source["thumb"];
	        this.platforms = this.convertValues(source["platforms"], ReadyPlatform);
	        this.warnings = source["warnings"];
	        this.canLive = source["canLive"];
	        this.fromChannel = source["fromChannel"];
	        this.game = source["game"];
	        this.extra = source["extra"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class StartReq {
	    episode: number;
	    title: string;
	    description: string;
	    thumbBase: string;
	
	    static createFrom(source: any = {}) {
	        return new StartReq(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.episode = source["episode"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.thumbBase = source["thumbBase"];
	    }
	}
	export class liveRun {
	    phase: string;
	    episode: number;
	    title: string;
	    // Go type: time
	    startedAt: any;
	    sessions: platform.Session[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new liveRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.episode = source["episode"];
	        this.title = source["title"];
	        this.startedAt = this.convertValues(source["startedAt"], null);
	        this.sessions = this.convertValues(source["sessions"], platform.Session);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class State {
	    phase: string;
	    config?: config.Config;
	    encoders: string[];
	    platforms: Record<string, PlatformInfo>;
	    run?: liveRun;
	    configDir: string;
	    version: string;
	    ffmpeg: string;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.config = this.convertValues(source["config"], config.Config);
	        this.encoders = source["encoders"];
	        this.platforms = this.convertValues(source["platforms"], PlatformInfo, true);
	        this.run = this.convertValues(source["run"], liveRun);
	        this.configDir = source["configDir"];
	        this.version = source["version"];
	        this.ffmpeg = source["ffmpeg"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace platform {
	
	export class FBPage {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new FBPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	export class Playlist {
	    id: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new Playlist(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	    }
	}
	export class Session {
	    platform: string;
	    mode: string;
	    id?: string;
	    watchUrl?: string;
	    live: boolean;
	    ended: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platform = source["platform"];
	        this.mode = source["mode"];
	        this.id = source["id"];
	        this.watchUrl = source["watchUrl"];
	        this.live = source["live"];
	        this.ended = source["ended"];
	        this.error = source["error"];
	    }
	}

}

export namespace update {
	
	export class Info {
	    version: string;
	    notes: string;
	    pageUrl: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new Info(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.notes = source["notes"];
	        this.pageUrl = source["pageUrl"];
	        this.size = source["size"];
	    }
	}

}

