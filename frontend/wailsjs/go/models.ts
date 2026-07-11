export namespace agent {
	
	export class PendingApprovalInfo {
	    toolUseId: string;
	    toolName: string;
	    toolArgs: Record<string, any>;
	    reason: string;
	    permissionSource?: string;
	
	    static createFrom(source: any = {}) {
	        return new PendingApprovalInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.toolUseId = source["toolUseId"];
	        this.toolName = source["toolName"];
	        this.toolArgs = source["toolArgs"];
	        this.reason = source["reason"];
	        this.permissionSource = source["permissionSource"];
	    }
	}

}

export namespace api {
	
	export class AutomationRunJSON {
	    id: string;
	    automationId: string;
	    chatId?: string;
	    status: string;
	    startedAt: string;
	    finishedAt?: string;
	    error?: string;
	    skipReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new AutomationRunJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.automationId = source["automationId"];
	        this.chatId = source["chatId"];
	        this.status = source["status"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.error = source["error"];
	        this.skipReason = source["skipReason"];
	    }
	}
	export class AutomationJSON {
	    id: string;
	    title: string;
	    description?: string;
	    prompt: string;
	    cron: string;
	    timezone: string;
	    enabled: boolean;
	    chatId?: string;
	    projectId?: string;
	    projectPath?: string;
	    model?: string;
	    permissionProfile?: string;
	    template?: string;
	    createdAt: string;
	    updatedAt: string;
	    nextRunAt?: string;
	    lastRunAt?: string;
	    lastStatus?: string;
	    lastError?: string;
	    lastChatId?: string;
	    runningRunId?: string;
	    runCount: number;
	    failureCount: number;
	    missedCount: number;
	    skippedOverlapCount: number;
	    history?: AutomationRunJSON[];
	
	    static createFrom(source: any = {}) {
	        return new AutomationJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.prompt = source["prompt"];
	        this.cron = source["cron"];
	        this.timezone = source["timezone"];
	        this.enabled = source["enabled"];
	        this.chatId = source["chatId"];
	        this.projectId = source["projectId"];
	        this.projectPath = source["projectPath"];
	        this.model = source["model"];
	        this.permissionProfile = source["permissionProfile"];
	        this.template = source["template"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.nextRunAt = source["nextRunAt"];
	        this.lastRunAt = source["lastRunAt"];
	        this.lastStatus = source["lastStatus"];
	        this.lastError = source["lastError"];
	        this.lastChatId = source["lastChatId"];
	        this.runningRunId = source["runningRunId"];
	        this.runCount = source["runCount"];
	        this.failureCount = source["failureCount"];
	        this.missedCount = source["missedCount"];
	        this.skippedOverlapCount = source["skippedOverlapCount"];
	        this.history = this.convertValues(source["history"], AutomationRunJSON);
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
	
	export class AutomationsResponse {
	    automations: AutomationJSON[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new AutomationsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.automations = this.convertValues(source["automations"], AutomationJSON);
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
	export class BackgroundCommandUpdate {
	    bash_id: string;
	    output?: string;
	    status?: string;
	    exited: boolean;
	    error?: string;
	    found: boolean;
	    metadata?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new BackgroundCommandUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bash_id = source["bash_id"];
	        this.output = source["output"];
	        this.status = source["status"];
	        this.exited = source["exited"];
	        this.error = source["error"];
	        this.found = source["found"];
	        this.metadata = source["metadata"];
	    }
	}
	export class CompactMarker {
	    // Go type: time
	    compactedAt?: any;
	    summarizedThroughMessageId?: string;
	    retainedFromMessageId?: string;
	    originalTokens?: number;
	    compactedTokens?: number;
	
	    static createFrom(source: any = {}) {
	        return new CompactMarker(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.compactedAt = this.convertValues(source["compactedAt"], null);
	        this.summarizedThroughMessageId = source["summarizedThroughMessageId"];
	        this.retainedFromMessageId = source["retainedFromMessageId"];
	        this.originalTokens = source["originalTokens"];
	        this.compactedTokens = source["compactedTokens"];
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
	export class QuestionOptionJSON {
	    label: string;
	    description: string;
	    preview?: string;
	
	    static createFrom(source: any = {}) {
	        return new QuestionOptionJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.description = source["description"];
	        this.preview = source["preview"];
	    }
	}
	export class QuestionJSON {
	    question: string;
	    header: string;
	    options: QuestionOptionJSON[];
	    multiSelect?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new QuestionJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.question = source["question"];
	        this.header = source["header"];
	        this.options = this.convertValues(source["options"], QuestionOptionJSON);
	        this.multiSelect = source["multiSelect"];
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
	export class StreamBlock {
	    id: string;
	    type: string;
	    content?: string;
	    name?: string;
	    args?: Record<string, any>;
	    toolUseId?: string;
	    status?: string;
	    result?: string;
	    isError?: boolean;
	    metadata?: Record<string, any>;
	    planFilePath?: string;
	    questions?: QuestionJSON[];
	    answers?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new StreamBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.content = source["content"];
	        this.name = source["name"];
	        this.args = source["args"];
	        this.toolUseId = source["toolUseId"];
	        this.status = source["status"];
	        this.result = source["result"];
	        this.isError = source["isError"];
	        this.metadata = source["metadata"];
	        this.planFilePath = source["planFilePath"];
	        this.questions = this.convertValues(source["questions"], QuestionJSON);
	        this.answers = source["answers"];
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
	export class MessageAttachment {
	    id: string;
	    kind: string;
	    name: string;
	    mimeType: string;
	    sizeBytes: number;
	    dataUrl?: string;
	    summary?: string;
	    contentType?: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new MessageAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.mimeType = source["mimeType"];
	        this.sizeBytes = source["sizeBytes"];
	        this.dataUrl = source["dataUrl"];
	        this.summary = source["summary"];
	        this.contentType = source["contentType"];
	        this.path = source["path"];
	    }
	}
	export class Usage {
	    input_tokens: number;
	    output_tokens: number;
	    cache_read_tokens: number;
	    cache_create_tokens: number;
	
	    static createFrom(source: any = {}) {
	        return new Usage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.input_tokens = source["input_tokens"];
	        this.output_tokens = source["output_tokens"];
	        this.cache_read_tokens = source["cache_read_tokens"];
	        this.cache_create_tokens = source["cache_create_tokens"];
	    }
	}
	export class Message {
	    id: string;
	    type: string;
	    content: string;
	    // Go type: time
	    timestamp: any;
	    tool_use_id?: string;
	    tool_name?: string;
	    processingDurationMs?: number;
	    usage?: Usage;
	    attachments?: MessageAttachment[];
	    originalInput?: string;
	    thinking?: string;
	    content_blocks_json?: string;
	    streamBlocks?: StreamBlock[];
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.content = source["content"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
	        this.tool_use_id = source["tool_use_id"];
	        this.tool_name = source["tool_name"];
	        this.processingDurationMs = source["processingDurationMs"];
	        this.usage = this.convertValues(source["usage"], Usage);
	        this.attachments = this.convertValues(source["attachments"], MessageAttachment);
	        this.originalInput = source["originalInput"];
	        this.thinking = source["thinking"];
	        this.content_blocks_json = source["content_blocks_json"];
	        this.streamBlocks = this.convertValues(source["streamBlocks"], StreamBlock);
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
	export class ChatDetail {
	    id: string;
	    title: string;
	    messages: Message[];
	    compactMarker?: CompactMarker;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.messages = this.convertValues(source["messages"], Message);
	        this.compactMarker = this.convertValues(source["compactMarker"], CompactMarker);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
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
	export class ChatInfo {
	    id: string;
	    title: string;
	    createdAt: string;
	    updatedAt: string;
	    sessionType?: string;
	    projectId?: string;
	    projectPath?: string;
	    pinnedAt?: string;
	    archivedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.sessionType = source["sessionType"];
	        this.projectId = source["projectId"];
	        this.projectPath = source["projectPath"];
	        this.pinnedAt = source["pinnedAt"];
	        this.archivedAt = source["archivedAt"];
	    }
	}
	export class ChatStreamAttachment {
	    name: string;
	    mimeType: string;
	    size: number;
	    dataBase64: string;
	    kind?: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatStreamAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mimeType = source["mimeType"];
	        this.size = source["size"];
	        this.dataBase64 = source["dataBase64"];
	        this.kind = source["kind"];
	        this.path = source["path"];
	    }
	}
	export class ChatStreamRequest {
	    text: string;
	    chatId?: string;
	    runId?: string;
	    model?: string;
	    permissionProfile?: string;
	    projectId?: string;
	    projectPath?: string;
	    startInPlanMode?: boolean;
	    attachments?: ChatStreamAttachment[];
	    userMessageId?: string;
	    reuseAttachmentsFromMessageId?: string;
	    rewindBeforeMessageId?: string;
	    originIm?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatStreamRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.chatId = source["chatId"];
	        this.runId = source["runId"];
	        this.model = source["model"];
	        this.permissionProfile = source["permissionProfile"];
	        this.projectId = source["projectId"];
	        this.projectPath = source["projectPath"];
	        this.startInPlanMode = source["startInPlanMode"];
	        this.attachments = this.convertValues(source["attachments"], ChatStreamAttachment);
	        this.userMessageId = source["userMessageId"];
	        this.reuseAttachmentsFromMessageId = source["reuseAttachmentsFromMessageId"];
	        this.rewindBeforeMessageId = source["rewindBeforeMessageId"];
	        this.originIm = source["originIm"];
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
	export class ChatsResponse {
	    chats: ChatInfo[];
	
	    static createFrom(source: any = {}) {
	        return new ChatsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chats = this.convertValues(source["chats"], ChatInfo);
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
	
	export class CreateAutomationRequest {
	    title: string;
	    description?: string;
	    prompt: string;
	    cron: string;
	    timezone?: string;
	    enabled?: boolean;
	    projectId?: string;
	    projectPath?: string;
	    model?: string;
	    template?: string;
	
	    static createFrom(source: any = {}) {
	        return new CreateAutomationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.description = source["description"];
	        this.prompt = source["prompt"];
	        this.cron = source["cron"];
	        this.timezone = source["timezone"];
	        this.enabled = source["enabled"];
	        this.projectId = source["projectId"];
	        this.projectPath = source["projectPath"];
	        this.model = source["model"];
	        this.template = source["template"];
	    }
	}
	export class CreateChatResponse {
	    chat: ChatInfo;
	
	    static createFrom(source: any = {}) {
	        return new CreateChatResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chat = this.convertValues(source["chat"], ChatInfo);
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
	export class ProjectInfo {
	    id: string;
	    name: string;
	    path: string;
	    defaultModel?: string;
	    permissionProfile?: string;
	    gitUrl?: string;
	    defaultBranch?: string;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.defaultModel = source["defaultModel"];
	        this.permissionProfile = source["permissionProfile"];
	        this.gitUrl = source["gitUrl"];
	        this.defaultBranch = source["defaultBranch"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class CreateProjectResponse {
	    project: ProjectInfo;
	
	    static createFrom(source: any = {}) {
	        return new CreateProjectResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.project = this.convertValues(source["project"], ProjectInfo);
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
	export class DeleteChatResponse {
	    success: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DeleteChatResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	    }
	}
	export class DeleteCustomModelRequest {
	    provider_id: string;
	    model_id: string;
	
	    static createFrom(source: any = {}) {
	        return new DeleteCustomModelRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.model_id = source["model_id"];
	    }
	}
	export class DeleteCustomProviderRequest {
	    provider_id: string;
	
	    static createFrom(source: any = {}) {
	        return new DeleteCustomProviderRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	    }
	}
	export class DeleteResponse {
	    success: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DeleteResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	    }
	}
	export class ExecuteToolRequest {
	    tool_name: string;
	    input: number[];
	
	    static createFrom(source: any = {}) {
	        return new ExecuteToolRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tool_name = source["tool_name"];
	        this.input = source["input"];
	    }
	}
	export class ExecuteToolResponse {
	    tool_name: string;
	    result?: number[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ExecuteToolResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tool_name = source["tool_name"];
	        this.result = source["result"];
	        this.error = source["error"];
	    }
	}
	export class FileTreeEntry {
	    name: string;
	    path: string;
	    relativePath: string;
	    isDir: boolean;
	    size: number;
	    modTime: string;
	
	    static createFrom(source: any = {}) {
	        return new FileTreeEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.relativePath = source["relativePath"];
	        this.isDir = source["isDir"];
	        this.size = source["size"];
	        this.modTime = source["modTime"];
	    }
	}
	export class GetChatResponse {
	    chat?: ChatDetail;
	
	    static createFrom(source: any = {}) {
	        return new GetChatResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chat = this.convertValues(source["chat"], ChatDetail);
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
	export class GlobalInstructionsResponse {
	    success: boolean;
	    content?: string;
	    path?: string;
	    exists: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new GlobalInstructionsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.content = source["content"];
	        this.path = source["path"];
	        this.exists = source["exists"];
	        this.error = source["error"];
	    }
	}
	export class HealthResponse {
	    status: string;
	    version: string;
	
	    static createFrom(source: any = {}) {
	        return new HealthResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.version = source["version"];
	    }
	}
	export class ListFilesResponse {
	    success: boolean;
	    root?: string;
	    path?: string;
	    files?: FileTreeEntry[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ListFilesResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.root = source["root"];
	        this.path = source["path"];
	        this.files = this.convertValues(source["files"], FileTreeEntry);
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
	export class ListProjectsResponse {
	    projects: ProjectInfo[];
	
	    static createFrom(source: any = {}) {
	        return new ListProjectsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projects = this.convertValues(source["projects"], ProjectInfo);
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
	
	
	export class ModelModalitiesJSON {
	    text: boolean;
	    audio: boolean;
	    image: boolean;
	    video: boolean;
	    pdf: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelModalitiesJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.audio = source["audio"];
	        this.image = source["image"];
	        this.video = source["video"];
	        this.pdf = source["pdf"];
	    }
	}
	export class ModelCapabilitiesJSON {
	    temperature: boolean;
	    reasoning: boolean;
	    attachment: boolean;
	    toolcall: boolean;
	    input: ModelModalitiesJSON;
	    output: ModelModalitiesJSON;
	    interleaved?: any;
	
	    static createFrom(source: any = {}) {
	        return new ModelCapabilitiesJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.temperature = source["temperature"];
	        this.reasoning = source["reasoning"];
	        this.attachment = source["attachment"];
	        this.toolcall = source["toolcall"];
	        this.input = this.convertValues(source["input"], ModelModalitiesJSON);
	        this.output = this.convertValues(source["output"], ModelModalitiesJSON);
	        this.interleaved = source["interleaved"];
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
	export class ModelCostCacheJSON {
	    read: number;
	    write: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelCostCacheJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.read = source["read"];
	        this.write = source["write"];
	    }
	}
	export class ModelCostJSON {
	    input: number;
	    output: number;
	    cache: ModelCostCacheJSON;
	
	    static createFrom(source: any = {}) {
	        return new ModelCostJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.input = source["input"];
	        this.output = source["output"];
	        this.cache = this.convertValues(source["cache"], ModelCostCacheJSON);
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
	export class ModelLimitJSON {
	    context: number;
	    input?: number;
	    output: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelLimitJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.context = source["context"];
	        this.input = source["input"];
	        this.output = source["output"];
	    }
	}
	
	export class ModelRefJSON {
	    provider_id: string;
	    model_id: string;
	    variant?: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelRefJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.model_id = source["model_id"];
	        this.variant = source["variant"];
	    }
	}
	
	export class ProjectInstructionsResponse {
	    success: boolean;
	    content?: string;
	    path?: string;
	    exists: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProjectInstructionsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.content = source["content"];
	        this.path = source["path"];
	        this.exists = source["exists"];
	        this.error = source["error"];
	    }
	}
	export class ProviderAPIJSON {
	    id: string;
	    url: string;
	    npm: string;
	    adapter_id?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderAPIJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.url = source["url"];
	        this.npm = source["npm"];
	        this.adapter_id = source["adapter_id"];
	    }
	}
	export class ProviderAuthJSON {
	    type?: string;
	    key?: string;
	    env?: string;
	    metadata?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ProviderAuthJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.key = source["key"];
	        this.env = source["env"];
	        this.metadata = source["metadata"];
	    }
	}
	export class ProviderModelJSON {
	    id: string;
	    provider_id: string;
	    name: string;
	    family?: string;
	    custom?: boolean;
	    auth?: ProviderAuthJSON;
	    auth_status?: string;
	    auth_source?: string;
	    api: ProviderAPIJSON;
	    capabilities: ModelCapabilitiesJSON;
	    limit: ModelLimitJSON;
	    cost: ModelCostJSON;
	    status: string;
	    options?: Record<string, any>;
	    headers?: Record<string, string>;
	    release_date?: string;
	    variants?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ProviderModelJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.provider_id = source["provider_id"];
	        this.name = source["name"];
	        this.family = source["family"];
	        this.custom = source["custom"];
	        this.auth = this.convertValues(source["auth"], ProviderAuthJSON);
	        this.auth_status = source["auth_status"];
	        this.auth_source = source["auth_source"];
	        this.api = this.convertValues(source["api"], ProviderAPIJSON);
	        this.capabilities = this.convertValues(source["capabilities"], ModelCapabilitiesJSON);
	        this.limit = this.convertValues(source["limit"], ModelLimitJSON);
	        this.cost = this.convertValues(source["cost"], ModelCostJSON);
	        this.status = source["status"];
	        this.options = source["options"];
	        this.headers = source["headers"];
	        this.release_date = source["release_date"];
	        this.variants = source["variants"];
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
	export class ProviderSecretResponse {
	    provider_id: string;
	    model_id?: string;
	    key?: string;
	    env?: string;
	    has_key: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSecretResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.model_id = source["model_id"];
	        this.key = source["key"];
	        this.env = source["env"];
	        this.has_key = source["has_key"];
	    }
	}
	export class ProviderSpecJSON {
	    id: string;
	    name: string;
	    source?: string;
	    env: string[];
	    key?: string;
	    auth_status?: string;
	    auth_source?: string;
	    options?: Record<string, any>;
	    models: ProviderModelJSON[];
	    oauth?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSpecJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.env = source["env"];
	        this.key = source["key"];
	        this.auth_status = source["auth_status"];
	        this.auth_source = source["auth_source"];
	        this.options = source["options"];
	        this.models = this.convertValues(source["models"], ProviderModelJSON);
	        this.oauth = source["oauth"];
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
	export class ProvidersResponse {
	    model?: ModelRefJSON;
	    providers: ProviderSpecJSON[];
	
	    static createFrom(source: any = {}) {
	        return new ProvidersResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = this.convertValues(source["model"], ModelRefJSON);
	        this.providers = this.convertValues(source["providers"], ProviderSpecJSON);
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
	
	
	export class SetActiveModelRefRequest {
	    model: ModelRefJSON;
	
	    static createFrom(source: any = {}) {
	        return new SetActiveModelRefRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = this.convertValues(source["model"], ModelRefJSON);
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
	export class SetProviderAuthRequest {
	    provider_id: string;
	    clear?: boolean;
	    type?: string;
	    key?: string;
	    env?: string;
	    options?: Record<string, any>;
	    metadata?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new SetProviderAuthRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.clear = source["clear"];
	        this.type = source["type"];
	        this.key = source["key"];
	        this.env = source["env"];
	        this.options = source["options"];
	        this.metadata = source["metadata"];
	    }
	}
	export class SkillDefinition {
	    name: string;
	    description: string;
	    when_to_use?: string;
	    argument_hint?: string;
	    loaded_from?: string;
	    content?: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SkillDefinition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.when_to_use = source["when_to_use"];
	        this.argument_hint = source["argument_hint"];
	        this.loaded_from = source["loaded_from"];
	        this.content = source["content"];
	        this.enabled = source["enabled"];
	    }
	}
	export class SkillUploadResponse {
	    success: boolean;
	    skill_name?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new SkillUploadResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.skill_name = source["skill_name"];
	        this.error = source["error"];
	    }
	}
	
	export class SubAgentTranscriptResponse {
	    agentId: string;
	    parentChatId: string;
	    parentAgentId?: string;
	    parentToolUseId?: string;
	    agentType?: string;
	    description?: string;
	    status?: string;
	    startedAt?: string;
	    completedAt?: string;
	    messages: Message[];
	
	    static createFrom(source: any = {}) {
	        return new SubAgentTranscriptResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentId = source["agentId"];
	        this.parentChatId = source["parentChatId"];
	        this.parentAgentId = source["parentAgentId"];
	        this.parentToolUseId = source["parentToolUseId"];
	        this.agentType = source["agentType"];
	        this.description = source["description"];
	        this.status = source["status"];
	        this.startedAt = source["startedAt"];
	        this.completedAt = source["completedAt"];
	        this.messages = this.convertValues(source["messages"], Message);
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
	export class TestModelRefRequest {
	    model: ModelRefJSON;
	    tool?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TestModelRefRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = this.convertValues(source["model"], ModelRefJSON);
	        this.tool = source["tool"];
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
	export class TodoItemJSON {
	    content: string;
	    status: string;
	    priority: string;
	
	    static createFrom(source: any = {}) {
	        return new TodoItemJSON(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.content = source["content"];
	        this.status = source["status"];
	        this.priority = source["priority"];
	    }
	}
	export class ToolDefinition {
	    name: string;
	    description: string;
	    input_schema: number[];
	
	    static createFrom(source: any = {}) {
	        return new ToolDefinition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.input_schema = source["input_schema"];
	    }
	}
	export class UpdateAutomationRequest {
	    title?: string;
	    description?: string;
	    prompt?: string;
	    cron?: string;
	    timezone?: string;
	    enabled?: boolean;
	    projectId?: string;
	    projectPath?: string;
	    model?: string;
	    template?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateAutomationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.description = source["description"];
	        this.prompt = source["prompt"];
	        this.cron = source["cron"];
	        this.timezone = source["timezone"];
	        this.enabled = source["enabled"];
	        this.projectId = source["projectId"];
	        this.projectPath = source["projectPath"];
	        this.model = source["model"];
	        this.template = source["template"];
	    }
	}
	export class UpsertCustomModelRequest {
	    provider_id: string;
	    provider_name?: string;
	    previous_provider_id?: string;
	    previous_model_id?: string;
	    base_url?: string;
	    adapter_id?: string;
	    api_key?: string;
	    env?: string;
	    model: ProviderModelJSON;
	    adapter_options?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new UpsertCustomModelRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.provider_name = source["provider_name"];
	        this.previous_provider_id = source["previous_provider_id"];
	        this.previous_model_id = source["previous_model_id"];
	        this.base_url = source["base_url"];
	        this.adapter_id = source["adapter_id"];
	        this.api_key = source["api_key"];
	        this.env = source["env"];
	        this.model = this.convertValues(source["model"], ProviderModelJSON);
	        this.adapter_options = source["adapter_options"];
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
	export class UpsertCustomProviderRequest {
	    provider_id: string;
	    provider_name: string;
	
	    static createFrom(source: any = {}) {
	        return new UpsertCustomProviderRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider_id = source["provider_id"];
	        this.provider_name = source["provider_name"];
	    }
	}

}

export namespace app {
	
	export class UpdateInfo {
	    currentVersion: string;
	    latestVersion: string;
	    available: boolean;
	    releaseName: string;
	    releaseNotes: string;
	    releaseUrl: string;
	    publishedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.available = source["available"];
	        this.releaseName = source["releaseName"];
	        this.releaseNotes = source["releaseNotes"];
	        this.releaseUrl = source["releaseUrl"];
	        this.publishedAt = source["publishedAt"];
	    }
	}
	export class imReadiness {
	    state: string;
	    connectedCount: number;
	    pairedCount: number;
	    connectedChannel: string;
	    channelStates: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new imReadiness(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.connectedCount = source["connectedCount"];
	        this.pairedCount = source["pairedCount"];
	        this.connectedChannel = source["connectedChannel"];
	        this.channelStates = source["channelStates"];
	    }
	}

}

export namespace automation {
	
	export class RunRequest {
	    AutomationID: string;
	    RunID: string;
	    ChatID: string;
	    Prompt: string;
	    Title: string;
	    ProjectID: string;
	    ProjectPath: string;
	    Model: string;
	
	    static createFrom(source: any = {}) {
	        return new RunRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.AutomationID = source["AutomationID"];
	        this.RunID = source["RunID"];
	        this.ChatID = source["ChatID"];
	        this.Prompt = source["Prompt"];
	        this.Title = source["Title"];
	        this.ProjectID = source["ProjectID"];
	        this.ProjectPath = source["ProjectPath"];
	        this.Model = source["Model"];
	    }
	}
	export class RunResult {
	    ChatID: string;
	    RunID: string;
	
	    static createFrom(source: any = {}) {
	        return new RunResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ChatID = source["ChatID"];
	        this.RunID = source["RunID"];
	    }
	}

}

export namespace channels {
	
	export class InboundAttachment {
	    Name: string;
	    MimeType: string;
	    Data: number[];
	
	    static createFrom(source: any = {}) {
	        return new InboundAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.MimeType = source["MimeType"];
	        this.Data = source["Data"];
	    }
	}
	export class OutboundMedia {
	    Name: string;
	    MimeType: string;
	    Data: number[];
	    IsImage: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OutboundMedia(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.MimeType = source["MimeType"];
	        this.Data = source["Data"];
	        this.IsImage = source["IsImage"];
	    }
	}
	export class RunHandle {
	    ChatID: string;
	
	    static createFrom(source: any = {}) {
	        return new RunHandle(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ChatID = source["ChatID"];
	    }
	}
	export class RunSpec {
	    Text: string;
	    ChatID: string;
	    ProjectID: string;
	    ProjectPath: string;
	    PermissionProfile: string;
	    StartInPlanMode: boolean;
	    Attachments: InboundAttachment[];
	
	    static createFrom(source: any = {}) {
	        return new RunSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Text = source["Text"];
	        this.ChatID = source["ChatID"];
	        this.ProjectID = source["ProjectID"];
	        this.ProjectPath = source["ProjectPath"];
	        this.PermissionProfile = source["PermissionProfile"];
	        this.StartInPlanMode = source["StartInPlanMode"];
	        this.Attachments = this.convertValues(source["Attachments"], InboundAttachment);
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

export namespace mcp {
	
	export class AuthResult {
	    server: string;
	    status: string;
	    message?: string;
	    url?: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.status = source["status"];
	        this.message = source["message"];
	        this.url = source["url"];
	    }
	}
	export class ReadResourceContent {
	    uri: string;
	    mimeType?: string;
	    text?: string;
	    blobPath?: string;
	    bytes?: number;
	
	    static createFrom(source: any = {}) {
	        return new ReadResourceContent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uri = source["uri"];
	        this.mimeType = source["mimeType"];
	        this.text = source["text"];
	        this.blobPath = source["blobPath"];
	        this.bytes = source["bytes"];
	    }
	}
	export class ReadResourceResult {
	    server: string;
	    uri: string;
	    contents: ReadResourceContent[];
	    metadata?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new ReadResourceResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.uri = source["uri"];
	        this.contents = this.convertValues(source["contents"], ReadResourceContent);
	        this.metadata = source["metadata"];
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
	export class RenderedPromptMessage {
	    role: string;
	    content: string;
	
	    static createFrom(source: any = {}) {
	        return new RenderedPromptMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	    }
	}
	export class RenderPromptResult {
	    server: string;
	    name: string;
	    messages: RenderedPromptMessage[];
	    metadata?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new RenderPromptResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.name = source["name"];
	        this.messages = this.convertValues(source["messages"], RenderedPromptMessage);
	        this.metadata = source["metadata"];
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
	    tools: types.McpToolInfo[];
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tools = this.convertValues(source["tools"], types.McpToolInfo);
	        this.message = source["message"];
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

export namespace subagent {
	
	export class SubAgentInfo {
	    id: string;
	    agent_type: string;
	    description: string;
	    parent_id: string;
	    parent_agent_id?: string;
	    parent_tool_use_id?: string;
	
	    static createFrom(source: any = {}) {
	        return new SubAgentInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agent_type = source["agent_type"];
	        this.description = source["description"];
	        this.parent_id = source["parent_id"];
	        this.parent_agent_id = source["parent_agent_id"];
	        this.parent_tool_use_id = source["parent_tool_use_id"];
	    }
	}

}

export namespace types {
	
	export class McpOAuthConfig {
	    enabled?: boolean;
	    clientId?: string;
	    clientSecret?: string;
	    scopes?: string[];
	    authUrl?: string;
	    tokenUrl?: string;
	    redirectUrl?: string;
	
	    static createFrom(source: any = {}) {
	        return new McpOAuthConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.clientId = source["clientId"];
	        this.clientSecret = source["clientSecret"];
	        this.scopes = source["scopes"];
	        this.authUrl = source["authUrl"];
	        this.tokenUrl = source["tokenUrl"];
	        this.redirectUrl = source["redirectUrl"];
	    }
	}
	export class McpPromptArgument {
	    name: string;
	    title?: string;
	    description?: string;
	    required?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new McpPromptArgument(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.required = source["required"];
	    }
	}
	export class McpPromptInfo {
	    server: string;
	    name: string;
	    commandName: string;
	    title?: string;
	    description?: string;
	    arguments?: McpPromptArgument[];
	
	    static createFrom(source: any = {}) {
	        return new McpPromptInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.name = source["name"];
	        this.commandName = source["commandName"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.arguments = this.convertValues(source["arguments"], McpPromptArgument);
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
	export class McpResourceInfo {
	    server: string;
	    uri: string;
	    name?: string;
	    title?: string;
	    description?: string;
	    mimeType?: string;
	    size?: number;
	
	    static createFrom(source: any = {}) {
	        return new McpResourceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.uri = source["uri"];
	        this.name = source["name"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.mimeType = source["mimeType"];
	        this.size = source["size"];
	    }
	}
	export class McpServerConfig {
	    name?: string;
	    type?: string;
	    command?: string;
	    args?: string[];
	    env?: Record<string, string>;
	    cwd?: string;
	    url?: string;
	    headers?: Record<string, string>;
	    envHeaders?: Record<string, string>;
	    oauth?: McpOAuthConfig;
	    timeoutMs?: number;
	    enabled?: boolean;
	    exposure?: string;
	    readOnlyTools?: string[];
	    trusted?: boolean;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new McpServerConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.env = source["env"];
	        this.cwd = source["cwd"];
	        this.url = source["url"];
	        this.headers = source["headers"];
	        this.envHeaders = source["envHeaders"];
	        this.oauth = this.convertValues(source["oauth"], McpOAuthConfig);
	        this.timeoutMs = source["timeoutMs"];
	        this.enabled = source["enabled"];
	        this.exposure = source["exposure"];
	        this.readOnlyTools = source["readOnlyTools"];
	        this.trusted = source["trusted"];
	        this.source = source["source"];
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
	export class McpServerStatus {
	    name: string;
	    type: string;
	    enabled: boolean;
	    exposure: string;
	    state: string;
	    lastError?: string;
	    toolCount?: number;
	    resourceCount?: number;
	    promptCount?: number;
	    updatedAt?: string;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new McpServerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.enabled = source["enabled"];
	        this.exposure = source["exposure"];
	        this.state = source["state"];
	        this.lastError = source["lastError"];
	        this.toolCount = source["toolCount"];
	        this.resourceCount = source["resourceCount"];
	        this.promptCount = source["promptCount"];
	        this.updatedAt = source["updatedAt"];
	        this.source = source["source"];
	    }
	}
	export class McpToolInfo {
	    name: string;
	    server: string;
	    originalName: string;
	    description?: string;
	    inputSchema?: number[];
	    exposure: string;
	    readOnly: boolean;
	
	    static createFrom(source: any = {}) {
	        return new McpToolInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.server = source["server"];
	        this.originalName = source["originalName"];
	        this.description = source["description"];
	        this.inputSchema = source["inputSchema"];
	        this.exposure = source["exposure"];
	        this.readOnly = source["readOnly"];
	    }
	}

}

