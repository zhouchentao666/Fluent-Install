export namespace main {
	
	export class AppConfig {
	    theme: string;
	    accent_color: string;
	    window_effect: string;
	    font_size: string;
	    custom_bg_path: string;
	    custom_bg_overlay_opacity: number;
	    custom_bg_blur: number;
	
	    static createFrom(source: any = {}) {
	        return new AppConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.accent_color = source["accent_color"];
	        this.window_effect = source["window_effect"];
	        this.font_size = source["font_size"];
	        this.custom_bg_path = source["custom_bg_path"];
	        this.custom_bg_overlay_opacity = source["custom_bg_overlay_opacity"];
	        this.custom_bg_blur = source["custom_bg_blur"];
	    }
	}
	export class Game {
	    appid: string;
	    game_name: string;
	    source_type: string;
	    mode: string;
	
	    static createFrom(source: any = {}) {
	        return new Game(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appid = source["appid"];
	        this.game_name = source["game_name"];
	        this.source_type = source["source_type"];
	        this.mode = source["mode"];
	    }
	}
	export class InstalledGamesResult {
	    games: Game[];
	    unlocker_type: string;
	
	    static createFrom(source: any = {}) {
	        return new InstalledGamesResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.games = this.convertValues(source["games"], Game);
	        this.unlocker_type = source["unlocker_type"];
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
	export class SearchResult {
	    appid: string;
	    name: string;
	    header_image: string;
	    cover_urls: string[];
	
	    static createFrom(source: any = {}) {
	        return new SearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appid = source["appid"];
	        this.name = source["name"];
	        this.header_image = source["header_image"];
	        this.cover_urls = source["cover_urls"];
	    }
	}
	export class UnlockRequest {
	    appid: string;
	    name: string;
	    source: string;
	    use_auto_update: boolean;
	    add_all_dlc: boolean;
	    patch_depot_key: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UnlockRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appid = source["appid"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.use_auto_update = source["use_auto_update"];
	        this.add_all_dlc = source["add_all_dlc"];
	        this.patch_depot_key = source["patch_depot_key"];
	    }
	}
	export class UnlockResult {
	    success: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new UnlockResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.message = source["message"];
	    }
	}
	export class UnlockerStatus {
	    steam_path: string;
	    unlocker_type: string;
	    force_unlocker: string;
	
	    static createFrom(source: any = {}) {
	        return new UnlockerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steam_path = source["steam_path"];
	        this.unlocker_type = source["unlocker_type"];
	        this.force_unlocker = source["force_unlocker"];
	    }
	}

}

