package ts3

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Channel é um canal do servidor.
type Channel struct {
	ID              int
	ParentID        int
	Order           int // id do canal anterior no mesmo pai (0 = primeiro)
	Name            string
	Topic           string
	Description     string
	DescriptionSet  bool // a descrição já foi pedida ao servidor
	Codec           int
	CodecQuality    int
	MaxClients      int // -1 = ilimitado
	IsDefault       bool
	HasPassword     bool
	IsPermanent     bool
	IsSemiPermanent bool
	NeededTalkPower int
	IconID          uint32 // 0 = sem ícone
	BannerURL       string // imagem mostrada nas informações do canal
	BannerMode      int    // ajuste da imagem: 0 = nenhum, 1 = esticar, 2 = manter a proporção
	// MaxFamilyClients é o limite de pessoas somando os subcanais: -1 = sem
	// limite, -2 = o mesmo do canal pai.
	MaxFamilyClients int

	// Últimos limites numéricos informados. Uma edição só traz o que mudou:
	// ao desligar o "sem limite" sem mexer no número, ele não vem de novo.
	lastMax, lastFamilyMax int
}

// Valores especiais de Channel.MaxFamilyClients.
const (
	FamilyUnlimited = -1
	FamilyInherited = -2
)

// GroupInfo é um grupo de servidor ou de canal.
type GroupInfo struct {
	Name   string
	IconID uint32 // 0 = sem ícone; 100–600 = ícones padrão do TeamSpeak
	SortID int
	Type   int // 0 = modelo, 1 = normal (atribuível), 2 = ServerQuery
	// NameMode diz se o nome do grupo aparece junto do apelido na árvore:
	// 0 = não, 1 = antes ("[Grupo] Apelido"), 2 = depois ("Apelido [Grupo]").
	NameMode int
	// Poder exigido para modificar o grupo, pôr alguém nele e tirar.
	NeededModify, NeededAdd, NeededRemove int
}

// parseGroups lê uma lista de grupos; idKey é "sgid" (servidor) ou "cgid" (canal).
func parseGroups(items []map[string]string, idKey string) map[int]GroupInfo {
	groups := make(map[int]GroupInfo, min(len(items), maxGroups))
	for _, it := range items {
		id := atoi(it[idKey])
		if id <= 0 || len(groups) >= maxGroups {
			continue
		}
		groups[id] = GroupInfo{
			Name: it["name"], IconID: iconID(it["iconid"]), SortID: atoi(it["sortid"]),
			NameMode: atoi(it["namemode"]), Type: atoi(it["type"]),
			NeededModify: atoi(it["n_modifyp"]), NeededAdd: atoi(it["n_member_addp"]), NeededRemove: atoi(it["n_member_removep"]),
		}
	}
	return groups
}

// ClientInfo é um cliente visível no servidor.
type ClientInfo struct {
	ID             uint16
	ChannelID      int
	Nickname       string
	UID            string
	DatabaseID     int
	Type           int // 0 = cliente normal, 1 = ServerQuery
	InputMuted     bool
	OutputMuted    bool
	Away           bool
	AwayMessage    string
	TalkPower      int
	IsRecording    bool
	Country        string
	ServerGroups   []int
	ChannelGroupID int
	Version        string
	Platform       string
	MetaData       string // texto livre que o cliente informa ao entrar (client_meta_data)
	Description    string
	ConnectedSince time.Time // zero = desconhecido

	IconID             uint32
	Avatar             string // marca do avatar (o MD5 do arquivo); "" = sem avatar
	InputHardware      bool   // microfone presente/ativado
	OutputHardware     bool   // saída de som presente/ativada
	IsChannelCommander bool
	IsPrioritySpeaker  bool
	TalkRequest        bool
	TalkRequestMessage string
	IsTalker           bool // recebeu a palavra num canal moderado
}

// ServerInfo são os dados do servidor virtual.
type ServerInfo struct {
	Name           string
	WelcomeMessage string
	Version        string
	Platform       string
	MaxClients     int
	UID            string
	BannerURL      string // imagem do banner
	BannerLink     string // endereço aberto ao clicar no banner
	IconID         uint32 // 0 = sem ícone

	// Aviso ao entrar (host message) e como mostrá-lo (HostMessage*).
	HostMessage     string
	HostMessageMode int

	// Botão do servidor (host button): imagem, dica e endereço.
	ButtonURL     string
	ButtonTooltip string
	ButtonLink    string

	// Grupos dados a quem entra e a quem cria um canal (0 = desconhecido).
	DefaultServerGroup       int
	DefaultChannelGroup      int
	DefaultChannelAdminGroup int
}

// Modos de ServerInfo.HostMessageMode.
const (
	HostMessageNone  = 0 // não mostra
	HostMessageLog   = 1 // no registro do servidor
	HostMessageModal = 2 // numa janela
	HostMessageQuit  = 3 // numa janela, e quem entrou deve sair
)

// applyServerFields aplica o que veio num initserver, notifyserveredited ou
// notifyserverupdated: cada um traz só uma parte dos campos.
func applyServerFields(info *ServerInfo, it map[string]string) {
	for k, v := range it {
		switch k {
		case "virtualserver_name":
			info.Name = v
		case "virtualserver_welcomemessage":
			info.WelcomeMessage = v
		case "virtualserver_version":
			info.Version = v
		case "virtualserver_platform":
			info.Platform = v
		case "virtualserver_maxclients":
			info.MaxClients = atoi(v)
		case "virtualserver_unique_identifier":
			info.UID = v
		case "virtualserver_hostbanner_gfx_url":
			info.BannerURL = v
		case "virtualserver_hostbanner_url":
			info.BannerLink = v
		case "virtualserver_icon_id":
			info.IconID = iconID(v)
		case "virtualserver_hostmessage":
			info.HostMessage = v
		case "virtualserver_hostmessage_mode":
			info.HostMessageMode = atoi(v)
		case "virtualserver_hostbutton_gfx_url":
			info.ButtonURL = v
		case "virtualserver_hostbutton_tooltip":
			info.ButtonTooltip = v
		case "virtualserver_hostbutton_url":
			info.ButtonLink = v
		case "virtualserver_default_server_group":
			info.DefaultServerGroup = atoi(v)
		case "virtualserver_default_channel_group":
			info.DefaultChannelGroup = atoi(v)
		case "virtualserver_default_channel_admin_group":
			info.DefaultChannelAdminGroup = atoi(v)
		}
	}
}

// OrderedChannel é um canal já posicionado na árvore.
type OrderedChannel struct {
	Channel Channel
	Depth   int
}

// Snapshot é uma cópia consistente do estado do servidor.
type Snapshot struct {
	Connected     bool
	Server        ServerInfo
	SelfID        uint16
	SelfChannelID int
	Channels      []OrderedChannel // em ordem de exibição (profundidade primeiro)
	Clients       []ClientInfo     // ordenados por apelido
	ServerGroups  map[int]GroupInfo
	ChannelGroups map[int]GroupInfo
	PermsRev      int // muda quando as nossas permissões mudam (OwnPermissions)
}

// TextMessage é uma mensagem de texto recebida.
type TextMessage struct {
	TargetMode  int // 1 = privada, 2 = canal, 3 = servidor
	Target      int
	InvokerID   int
	InvokerName string
	InvokerUID  string
	Text        string
}

// ClientEvent conta uma movimentação de cliente de forma estruturada (é ao que
// as automações do usuário reagem): alguém conectou ou saiu do servidor,
// entrou ou saiu do nosso canal, ou nós mesmos mudamos de canal.
type ClientEvent struct {
	Kind    string     // ClientConnected, ClientDisconnected, ClientJoined, ClientLeft ou SelfMoved
	Client  ClientInfo // quem (como estava no momento)
	From    int        // canal de origem (0 = acabou de conectar)
	To      int        // canal de destino (0 = saiu do servidor)
	Reason  string     // connected, switched, moved, kicked, disconnected, lost, server-kick ou banned
	Invoker string     // quem moveu, expulsou ou baniu, quando houver
}

const (
	ClientConnected    = "connected"    // conectou ao servidor (num canal que enxergamos)
	ClientDisconnected = "disconnected" // saiu do servidor
	ClientJoined       = "joined"       // entrou no nosso canal
	ClientLeft         = "left"         // saiu do nosso canal
	SelfMoved          = "self"         // nós mudamos de canal
)

// moveReason traduz o reasonid de uma troca de canal.
func moveReason(id string) string {
	switch id {
	case "1":
		return "moved"
	case "4":
		return "kicked"
	}
	return "switched"
}

// Limites do que o cliente guarda de um servidor. Servidores de verdade têm
// centenas de canais e dezenas de grupos; um mal-intencionado mandaria
// milhões, até a memória acabar (e a árvore de canais, que é percorrida em
// profundidade, estourar a pilha).
const (
	maxChannels    = 20000
	maxGroups      = 5000
	maxPermissions = 4096
	maxServerVars  = 256
)

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// iconID lê um id de ícone. É um CRC32 sem sinal, mas o servidor nem sempre o
// escreve assim: nos grupos ele vem como inteiro de 32 bits com sinal
// (-1407183326) e, nos canais e clientes do TS6, como esse mesmo negativo lido
// em 64 bits sem sinal (18446744072302368290). Os três são o mesmo ícone.
func iconID(s string) uint32 {
	var id uint32
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		id = uint32(n)
	} else if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		id = uint32(n)
	}
	if id == 0xFFFFFFFF {
		return 0 // alguns servidores usam -1 para "sem ícone"
	}
	return id
}

func applyChannelFields(ch *Channel, it map[string]string) {
	for k, v := range it {
		switch k {
		case "cpid", "pid":
			ch.ParentID = atoi(v)
		case "channel_order":
			ch.Order = atoi(v)
		case "channel_name":
			ch.Name = v
		case "channel_topic":
			ch.Topic = v
		case "channel_description":
			ch.Description = v
			ch.DescriptionSet = true
		case "channel_codec":
			ch.Codec = atoi(v)
		case "channel_codec_quality":
			ch.CodecQuality = atoi(v)
		case "channel_flag_default":
			ch.IsDefault = v == "1"
		case "channel_flag_password":
			ch.HasPassword = v == "1"
		case "channel_flag_permanent":
			ch.IsPermanent = v == "1"
		case "channel_flag_semi_permanent":
			ch.IsSemiPermanent = v == "1"
		case "channel_needed_talk_power":
			ch.NeededTalkPower = atoi(v)
		case "channel_icon_id":
			ch.IconID = iconID(v)
		case "channel_banner_gfx_url":
			ch.BannerURL = v
		case "channel_banner_mode":
			ch.BannerMode = atoi(v)
		}
	}
	// maxclients depende de dois campos; só recalcula quando algum veio.
	_, hasMax := it["channel_maxclients"]
	unl, hasUnl := it["channel_flag_maxclients_unlimited"]
	if hasMax {
		ch.lastMax = atoi(it["channel_maxclients"])
		ch.MaxClients = ch.lastMax
	}
	if hasUnl && unl == "1" {
		ch.MaxClients = -1
	} else if hasUnl && ch.MaxClients < 0 && ch.lastMax > 0 {
		ch.MaxClients = ch.lastMax
	}
	// O limite somando os subcanais depende de três; "sem limite" vence "o do
	// canal pai", que vence o número.
	famMax, hasMax := it["channel_maxfamilyclients"]
	inherited, hasInh := it["channel_flag_maxfamilyclients_inherited"]
	unl, hasUnl = it["channel_flag_maxfamilyclients_unlimited"]
	if hasMax {
		ch.lastFamilyMax = atoi(famMax)
	}
	switch {
	case unl == "1":
		ch.MaxFamilyClients = FamilyUnlimited
	case inherited == "1":
		ch.MaxFamilyClients = FamilyInherited
	case hasMax && ch.lastFamilyMax >= 0:
		ch.MaxFamilyClients = ch.lastFamilyMax
	case (hasUnl && ch.MaxFamilyClients == FamilyUnlimited || hasInh && ch.MaxFamilyClients == FamilyInherited) && ch.lastFamilyMax > 0:
		ch.MaxFamilyClients = ch.lastFamilyMax
	}
}

func applyClientFields(cl *ClientInfo, it map[string]string) {
	for k, v := range it {
		switch k {
		case "client_nickname":
			cl.Nickname = v
		case "client_unique_identifier":
			cl.UID = v
		case "client_database_id":
			cl.DatabaseID = atoi(v)
		case "client_type":
			cl.Type = atoi(v)
		case "client_input_muted":
			cl.InputMuted = v == "1"
		case "client_output_muted":
			cl.OutputMuted = v == "1"
		case "client_away":
			cl.Away = v == "1"
		case "client_away_message":
			cl.AwayMessage = v
		case "client_talk_power":
			cl.TalkPower = atoi(v)
		case "client_is_recording":
			cl.IsRecording = v == "1"
		case "client_country":
			cl.Country = v
		case "client_servergroups":
			cl.ServerGroups = cl.ServerGroups[:0]
			for _, g := range strings.Split(v, ",") {
				if g != "" {
					cl.ServerGroups = append(cl.ServerGroups, atoi(g))
				}
			}
		case "client_channel_group_id":
			cl.ChannelGroupID = atoi(v)
		case "client_version":
			cl.Version = v
		case "client_platform":
			cl.Platform = v
		case "client_meta_data":
			cl.MetaData = v
		case "client_description":
			cl.Description = v
		case "client_icon_id":
			cl.IconID = iconID(v)
		case "client_flag_avatar":
			cl.Avatar = v
		case "client_input_hardware":
			cl.InputHardware = v == "1"
		case "client_output_hardware":
			cl.OutputHardware = v == "1"
		case "client_is_channel_commander":
			cl.IsChannelCommander = v == "1"
		case "client_is_priority_speaker":
			cl.IsPrioritySpeaker = v == "1"
		case "client_talk_request":
			cl.TalkRequest = v != "" && v != "0"
		case "client_talk_request_msg":
			cl.TalkRequestMessage = v
		case "client_is_talker":
			cl.IsTalker = v == "1"
		}
	}
}

// orderChannels monta a árvore na ordem de exibição. Em cada pai os canais
// formam uma lista encadeada por channel_order (id do irmão anterior).
func orderChannels(chans map[int]*Channel) []OrderedChannel {
	children := make(map[int][]*Channel)
	for _, ch := range chans {
		parent := ch.ParentID
		if _, ok := chans[parent]; !ok {
			parent = 0 // pai desconhecido: mostra na raiz em vez de sumir
		}
		children[parent] = append(children[parent], ch)
	}

	sortSiblings := func(list []*Channel) []*Channel {
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		byPrev := make(map[int][]*Channel, len(list))
		ids := make(map[int]bool, len(list))
		for _, ch := range list {
			ids[ch.ID] = true
		}
		for _, ch := range list {
			prev := ch.Order
			if !ids[prev] {
				prev = 0
			}
			byPrev[prev] = append(byPrev[prev], ch)
		}
		out := make([]*Channel, 0, len(list))
		seen := make(map[int]bool, len(list))
		var walk func(prev int)
		walk = func(prev int) {
			for _, ch := range byPrev[prev] {
				if seen[ch.ID] {
					continue
				}
				seen[ch.ID] = true
				out = append(out, ch)
				walk(ch.ID)
			}
		}
		walk(0)
		for _, ch := range list { // ciclos/cadeias quebradas
			if !seen[ch.ID] {
				out = append(out, ch)
			}
		}
		return out
	}

	var out []OrderedChannel
	visited := make(map[int]bool, len(chans))
	var dfs func(parent, depth int)
	dfs = func(parent, depth int) {
		for _, ch := range sortSiblings(children[parent]) {
			if visited[ch.ID] {
				continue
			}
			visited[ch.ID] = true
			out = append(out, OrderedChannel{Channel: *ch, Depth: depth})
			dfs(ch.ID, depth+1)
		}
	}
	dfs(0, 0)
	return out
}
