package ts3

import (
	"errors"
	"hash/crc32"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Administração do servidor: permissões, grupos, ícones, configurações,
// pessoas que já passaram por ele, banimentos, chaves de privilégio, senhas
// temporárias, reclamações e registro. São os mesmos comandos do ServerQuery,
// enviados pela conexão normal; o servidor confere as nossas permissões em
// cada um.

// Códigos de recusa do servidor que têm tratamento próprio.
const (
	errEmptyResult = 1281 // a lista pedida está vazia
	ErrGroupInUse  = 2567 // o grupo tem gente dentro
)

// list faz um pedido de lista; lista vazia não é erro.
func (c *Client) list(cmd, reply string) ([]map[string]string, error) {
	items, err := c.ask(cmd, reply)
	var se *ServerError
	if errors.As(err, &se) && se.ID == errEmptyResult {
		return nil, nil
	}
	return items, err
}

func (c *Client) doAsk(cmd string, params ...Param) error {
	_, err := c.ask(BuildCommand(cmd, params...))
	return err
}

// buildList monta um comando com uma parte fixa e uma lista de itens separados
// por "|" (ex.: as permissões a gravar num grupo).
func buildList(cmd string, head []Param, items [][]Param) string {
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = strings.TrimPrefix(BuildCommand("", it...), " ")
	}
	return BuildCommand(cmd, head...) + " " + strings.Join(parts, "|")
}

// unixTime lê uma data do servidor; "" ou 0 é data nenhuma.
func unixTime(s string) time.Time {
	n, _ := strconv.ParseInt(s, 10, 64)
	if n <= 0 {
		return time.Time{}
	}
	if n > 1e11 {
		n /= 1000 // o TS6 informa algumas datas em milissegundos
	}
	return time.Unix(n, 0)
}

// ---------------------------------------------------------------- catálogo de permissões

// PermissionInfo é uma permissão que o servidor conhece.
type PermissionInfo struct {
	ID          int
	Name        string
	Description string // do servidor, em inglês
}

type permCatalog struct {
	mu   sync.Mutex
	sess *session // a conexão a que a lista pertence
	list []PermissionInfo
	err  error
}

var permName = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

// Catalog devolve as permissões que o servidor conhece, na ordem dele. É
// pedida uma vez por conexão, na primeira vez que alguém precisa.
func (c *Client) Catalog() ([]PermissionInfo, error) {
	s := c.session()
	if s == nil || !s.connected.Load() {
		return nil, errors.New("não conectado")
	}
	p := &c.perms
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sess == s {
		return p.list, p.err
	}
	// requestOnce, e não ask: quem chama pode ser o próprio explain.
	items, err := c.requestOnce("permissionlist", "notifypermissionlist")
	var se *ServerError
	if err != nil && (!errors.As(err, &se) || se.Flood()) {
		return nil, err // falha passageira: tenta de novo na próxima
	}
	p.sess, p.list, p.err = s, parseCatalog(items), err
	return p.list, p.err
}

// parseCatalog lê a lista de permissões. O número de cada uma, que é como o
// servidor se refere a ela nas recusas, é a posição na lista; os itens sem
// nome só marcam onde cada categoria acaba.
func parseCatalog(items []map[string]string) []PermissionInfo {
	var list []PermissionInfo
	for _, it := range items {
		name, ok := it["permname"]
		if !ok || len(list) >= maxPermissions {
			continue
		}
		if !permName.MatchString(name) {
			name = "" // ocupa o número, mas não aparece
		}
		desc := it["permdesc"]
		if r := []rune(desc); len(r) > 300 {
			desc = string(r[:300])
		}
		list = append(list, PermissionInfo{ID: len(list) + 1, Name: name, Description: desc})
	}
	return list
}

// grantBit marca, no número de uma permissão, que se trata do poder exigido
// para mudá-la, e não dela.
const grantBit = 1 << 15

func permissionByID(list []PermissionInfo, id int) string {
	if base := id &^ grantBit; base >= 1 && base <= len(list) {
		name := list[base-1].Name
		if name != "" && id&grantBit != 0 {
			return grantName(name)
		}
		return name
	}
	return ""
}

// grantName é o nome da permissão com o poder exigido para mudar name.
func grantName(name string) string {
	_, rest, _ := strings.Cut(name, "_")
	return grantPrefix + rest
}

func permissionLabel(name string) string {
	if t, ok := DescribePermission(name); ok {
		return "“" + t.Text + "” (" + name + ")"
	}
	return name
}

// explain completa uma recusa com o nome da permissão que faltou.
func (c *Client) explain(err error) error {
	se, ok := err.(*ServerError)
	if !ok || se.permID == 0 || se.Permission != "" {
		return err
	}
	if list, lerr := c.Catalog(); lerr == nil {
		se.Permission = permissionByID(list, se.permID)
	}
	return se
}

// OwnPermissions devolve as nossas permissões que o servidor informa: as que
// ligam ou desligam botões no cliente original. Não são todas: quase todas as de
// "poder" contra outra pessoa (expulsar, banir…) ficam de fora. Uma permissão
// ausente do mapa é desconhecida; valor 0 é "não temos".
func (c *Client) OwnPermissions() (map[string]int, error) {
	list, err := c.Catalog()
	if err != nil {
		return nil, err
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	own := make(map[string]int, len(c.ownPerms))
	// O servidor não cita o que nos falta: depois da primeira lista, o que ele
	// costuma informar e não veio é porque não temos. Só vale para o TS6, onde
	// a lista das informadas foi medida: noutro, esmaecer por engano impediria
	// quem pode, e deixar aceso só leva a uma recusa explicada.
	if len(c.ownPerms) > 0 && strings.HasPrefix(c.server.Version, "6.") {
		for _, p := range list {
			if t, ok := DescribePermission(p.Name); ok && t.Reported {
				own[p.Name] = 0
			}
		}
	}
	for id, value := range c.ownPerms {
		if name := permissionByID(list, id); name != "" {
			own[name] = value
		}
	}
	return own, nil
}

// ---------------------------------------------------------------- permissões

// Onde uma permissão pode ser atribuída.
const (
	PermServerGroup   = "servergroup"
	PermChannelGroup  = "channelgroup"
	PermChannel       = "channel"
	PermClient        = "client"
	PermChannelClient = "channelclient"
)

// PermTarget é a quem uma permissão está atribuída: um grupo, um canal, uma
// pessoa (pelo número dela no banco de dados do servidor) ou uma pessoa num
// canal (ID = o canal, ID2 = a pessoa).
type PermTarget struct {
	Kind string
	ID   int
	ID2  int
}

// Permission é uma permissão atribuída.
type Permission struct {
	Name    string
	Value   int
	Negated bool // só em grupos do servidor: passa na frente dos demais grupos
	Skip    bool // só em grupos do servidor e pessoas: ignora o grupo de canal
}

type permKind struct {
	command       string // o começo do nome dos comandos
	id, id2       string
	negated, skip bool
}

var permKinds = map[string]permKind{
	PermServerGroup:   {command: "servergroup", id: "sgid", negated: true, skip: true},
	PermChannelGroup:  {command: "channelgroup", id: "cgid"},
	PermChannel:       {command: "channel", id: "cid"},
	PermClient:        {command: "client", id: "cldbid", skip: true},
	PermChannelClient: {command: "channelclient", id: "cid", id2: "cldbid"},
}

func (t PermTarget) resolve() (permKind, []Param, error) {
	k, ok := permKinds[t.Kind]
	if !ok || t.ID <= 0 || k.id2 != "" && t.ID2 <= 0 {
		return k, nil, errors.New("alvo de permissão inválido")
	}
	params := []Param{{k.id, itoa(t.ID)}}
	if k.id2 != "" {
		params = append(params, Param{k.id2, itoa(t.ID2)})
	}
	return k, params, nil
}

// Permissions lista as permissões atribuídas a um alvo.
func (c *Client) Permissions(t PermTarget) ([]Permission, error) {
	k, params, err := t.resolve()
	if err != nil {
		return nil, err
	}
	items, err := c.list(BuildCommand(k.command+"permlist", params...)+" -permsid", "notify"+k.command+"permlist")
	if err != nil {
		return nil, err
	}
	perms := make([]Permission, 0, len(items))
	for _, it := range items {
		name := it["permsid"]
		if !permName.MatchString(name) {
			continue
		}
		p := Permission{Name: name, Value: atoi(it["permvalue"]), Negated: it["permnegated"] == "1", Skip: it["permskip"] == "1"}
		if name == "i_icon_id" {
			p.Value = int(iconID(it["permvalue"]))
		}
		perms = append(perms, p)
	}
	return perms, nil
}

// maxPermsPerCommand limita quantas permissões vão num comando.
const maxPermsPerCommand = 50

// SetPermissions grava permissões num alvo.
func (c *Client) SetPermissions(t PermTarget, perms []Permission) error {
	k, params, err := t.resolve()
	if err != nil {
		return err
	}
	items := make([][]Param, 0, len(perms))
	for _, p := range perms {
		if !permName.MatchString(p.Name) {
			return errors.New("nome de permissão inválido")
		}
		it := []Param{{"permsid", p.Name}, {"permvalue", itoa(p.Value)}}
		if k.negated {
			it = append(it, Param{"permnegated", boolParam(p.Negated)})
		}
		if k.skip {
			it = append(it, Param{"permskip", boolParam(p.Skip)})
		}
		items = append(items, it)
	}
	return c.eachChunk(k.command+"addperm", params, items)
}

// RemovePermissions tira permissões de um alvo.
func (c *Client) RemovePermissions(t PermTarget, names []string) error {
	k, params, err := t.resolve()
	if err != nil {
		return err
	}
	items := make([][]Param, 0, len(names))
	for _, name := range names {
		if !permName.MatchString(name) {
			return errors.New("nome de permissão inválido")
		}
		items = append(items, []Param{{"permsid", name}})
	}
	return c.eachChunk(k.command+"delperm", params, items)
}

func (c *Client) eachChunk(cmd string, head []Param, items [][]Param) error {
	for len(items) > 0 {
		n := min(len(items), maxPermsPerCommand)
		if _, err := c.ask(buildList(cmd, head, items[:n])); err != nil {
			return err
		}
		items = items[n:]
	}
	return nil
}

// PermAssignment é uma das atribuições que decidem o valor de uma permissão
// para uma pessoa num canal.
type PermAssignment struct {
	Kind    string // de onde vem (Perm*)
	GroupID int    // o grupo, quando vem de um
	Name    string
	Value   int
	Negated bool
	Skip    bool
}

// PermOverview lista tudo o que está atribuído a uma pessoa num canal, por
// todos os caminhos (grupos do servidor, grupo de canal, canal, a própria).
func (c *Client) PermOverview(channelID, databaseID int) ([]PermAssignment, error) {
	list, err := c.Catalog()
	if err != nil {
		return nil, err
	}
	items, err := c.list(BuildCommand("permoverview", Param{"cid", itoa(channelID)}, Param{"cldbid", itoa(databaseID)}, Param{"permid", "0"}), "notifypermoverview")
	if err != nil {
		return nil, err
	}
	out := make([]PermAssignment, 0, len(items))
	for _, it := range items {
		a := PermAssignment{Name: permissionByID(list, atoi(it["p"])), Value: atoi(it["v"]), Negated: it["n"] == "1", Skip: it["s"] == "1"}
		switch it["t"] {
		case "0":
			a.Kind, a.GroupID = PermServerGroup, atoi(it["id1"])
		case "1":
			a.Kind = PermClient
		case "2":
			a.Kind = PermChannel
		case "3":
			a.Kind, a.GroupID = PermChannelGroup, atoi(it["id2"])
		case "4":
			a.Kind = PermChannelClient
		default:
			continue
		}
		if a.Name != "" {
			out = append(out, a)
		}
	}
	return out, nil
}

// Effective calcula o valor que vale entre as atribuições de uma mesma
// permissão, na ordem de força do TeamSpeak (medida num servidor TS6):
//
//  1. entre os grupos do servidor vale o maior valor; se houver atribuições
//     negadas, só elas contam, e vale a menor;
//  2. a permissão da própria pessoa passa na frente dos grupos do servidor;
//  3. o grupo de canal passa na frente dos dois, a não ser que a atribuição
//     que venceu até ali esteja marcada como "pular";
//  4. a permissão da pessoa naquele canal passa na frente de todas.
//
// As permissões do canal não entram: elas dizem o que o canal exige, não o que
// a pessoa tem. winner é a posição da atribuição que venceu (-1 = nenhuma).
func Effective(list []PermAssignment) (value, winner int) {
	winner = -1
	negated := false
	for _, a := range list {
		negated = negated || a.Kind == PermServerGroup && a.Negated
	}
	for i, a := range list {
		if a.Kind != PermServerGroup || a.Negated != negated {
			continue
		}
		if winner < 0 || negated && a.Value < value || !negated && a.Value > value {
			value, winner = a.Value, i
		}
	}
	skip := winner >= 0 && list[winner].Skip
	for _, kind := range []string{PermClient, PermChannelGroup, PermChannelClient} {
		for i, a := range list {
			if a.Kind != kind || kind == PermChannelGroup && skip {
				continue
			}
			value, winner = a.Value, i
			if kind == PermClient {
				skip = a.Skip
			}
		}
	}
	return value, winner
}

// ---------------------------------------------------------------- grupos

type groupKind struct{ command, id, source, target, notifyMembers string }

func groupCommands(server bool) groupKind {
	if server {
		return groupKind{"servergroup", "sgid", "ssgid", "tsgid", "notifyservergroupclientlist"}
	}
	return groupKind{"channelgroup", "cgid", "scgid", "tcgid", "notifychannelgroupclientlist"}
}

func (c *Client) groupIDs(server bool) map[int]GroupInfo {
	snap := c.Snapshot()
	if server {
		return snap.ServerGroups
	}
	return snap.ChannelGroups
}

// CreateGroup cria um grupo do servidor ou de canal e devolve o número dele.
// Com source > 0, o novo começa com as permissões desse grupo.
func (c *Client) CreateGroup(server bool, name string, source int) (int, error) {
	k := groupCommands(server)
	before := c.groupIDs(server)
	params := []Param{{"name", name}, {"type", "1"}}
	cmd := k.command + "add"
	if source > 0 {
		cmd = k.command + "copy"
		params = []Param{{k.source, itoa(source)}, {k.target, "0"}, {"name", name}, {"type", "1"}}
	}
	if err := c.doAsk(cmd, params...); err != nil {
		return 0, err
	}
	// O servidor confirma sem dizer o número; a lista nova chega antes da
	// confirmação.
	id := 0
	for gid, g := range c.groupIDs(server) {
		if _, old := before[gid]; !old && g.Name == name && gid > id {
			id = gid
		}
	}
	return id, nil
}

func (c *Client) RenameGroup(server bool, groupID int, name string) error {
	k := groupCommands(server)
	return c.doAsk(k.command+"rename", Param{k.id, itoa(groupID)}, Param{"name", name})
}

// DeleteGroup apaga um grupo. Sem force, o servidor recusa se houver gente
// nele (ErrGroupInUse).
func (c *Client) DeleteGroup(server bool, groupID int, force bool) error {
	k := groupCommands(server)
	return c.doAsk(k.command+"del", Param{k.id, itoa(groupID)}, Param{"force", boolParam(force)})
}

// GroupMember é alguém que está num grupo, conectado ou não.
type GroupMember struct {
	DatabaseID int
	Nickname   string // o servidor só informa nos grupos do servidor
	UID        string
	ChannelID  int // em que canal, nos grupos de canal
}

func (c *Client) GroupMembers(server bool, groupID int) ([]GroupMember, error) {
	k := groupCommands(server)
	cmd := BuildCommand(k.command+"clientlist", Param{k.id, itoa(groupID)})
	if server {
		cmd += " -names"
	}
	items, err := c.list(cmd, k.notifyMembers)
	if err != nil {
		return nil, err
	}
	members := make([]GroupMember, 0, len(items))
	for _, it := range items {
		if id := atoi(it["cldbid"]); id > 0 {
			members = append(members, GroupMember{DatabaseID: id, Nickname: it["client_nickname"], UID: it["client_unique_identifier"], ChannelID: atoi(it["cid"])})
		}
	}
	return members, nil
}

// ServerGroupsOf devolve os grupos do servidor de uma pessoa, conectada ou não.
func (c *Client) ServerGroupsOf(databaseID int) ([]int, error) {
	items, err := c.list(BuildCommand("servergroupsbyclientid", Param{"cldbid", itoa(databaseID)}), "notifyservergroupsbyclientid")
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, it := range items {
		if id := atoi(it["sgid"]); id > 0 {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ---------------------------------------------------------------- ícones

// MaxIconSize é o maior ícone que o servidor aceita, em bytes.
const MaxIconSize = 8192

// IconFile é um ícone guardado no servidor.
type IconFile struct {
	ID       uint32
	Size     int64
	Modified time.Time
}

func (c *Client) ListIcons() ([]IconFile, error) {
	files, err := c.ListFiles(0, "/icons", "")
	if err != nil {
		return nil, err
	}
	var icons []IconFile
	for _, f := range files {
		num, ok := strings.CutPrefix(f.Name, "icon_")
		id, err := strconv.ParseUint(num, 10, 32)
		if !ok || err != nil || id == 0 || f.IsDir {
			continue
		}
		icons = append(icons, IconFile{ID: uint32(id), Size: f.Size, Modified: f.Modified})
	}
	sort.Slice(icons, func(i, j int) bool { return icons[i].ID < icons[j].ID })
	return icons, nil
}

// UploadIcon envia um ícone e devolve o número dele: o CRC32 do conteúdo, que
// é como todos os clientes o acham.
func (c *Client) UploadIcon(data []byte) (uint32, error) {
	if len(data) == 0 || len(data) > MaxIconSize {
		return 0, errors.New("o servidor aceita ícones de até 8 KB")
	}
	id := crc32.ChecksumIEEE(data)
	return id, c.UploadFile(0, "/icon_"+strconv.FormatUint(uint64(id), 10), "", data)
}

func (c *Client) DeleteIcon(id uint32) error {
	return c.DeleteFile(0, "/icon_"+strconv.FormatUint(uint64(id), 10), "")
}

// ---------------------------------------------------------------- configurações do servidor

// mergeServerVarsLocked guarda as configurações que o servidor acabou de
// informar. Chamar com c.mu travado.
func (c *Client) mergeServerVarsLocked(it map[string]string) {
	for k, v := range it {
		if !strings.HasPrefix(k, "virtualserver_") {
			continue
		}
		if _, known := c.serverVars[k]; known || len(c.serverVars) < maxServerVars {
			c.serverVars[k] = v
		}
	}
	applyServerFields(&c.server, it)
}

// ServerVars pede as configurações do servidor e devolve tudo o que se sabe
// delas: a resposta não repete o que já veio ao conectar (o nome, o banner,
// os grupos padrão…).
func (c *Client) ServerVars() (map[string]string, error) {
	items, err := c.ask("servergetvariables", "notifyserverupdated")
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(items) > 0 {
		c.mergeServerVarsLocked(items[0])
	}
	vars := make(map[string]string, len(c.serverVars))
	for k, v := range c.serverVars {
		vars[k] = v
	}
	c.mu.Unlock()
	c.stateChanged()
	return vars, nil
}

// EditServer muda configurações do servidor. O servidor confere uma permissão
// por item: quem chama manda só o que mudou.
func (c *Client) EditServer(params []Param) error {
	if len(params) == 0 {
		return nil
	}
	for _, p := range params {
		if !strings.HasPrefix(p.Key, "virtualserver_") || !permName.MatchString(p.Key) {
			return errors.New("configuração desconhecida")
		}
	}
	return c.doAsk("serveredit", params...)
}

// ---------------------------------------------------------------- canais

// MoveChannel põe um canal dentro de parentID (0 = raiz), logo depois do canal
// afterID (0 = primeiro).
func (c *Client) MoveChannel(channelID, parentID, afterID int) error {
	c.mu.RLock()
	ch, ok := c.channels[channelID]
	parent, order := 0, 0
	if ok {
		parent, order = ch.ParentID, ch.Order
	}
	c.mu.RUnlock()
	if !ok {
		return errors.New("canal inexistente")
	}
	if parent == parentID {
		// channelmove só troca o canal pai: dentro do mesmo, é uma edição.
		if order == afterID {
			return nil
		}
		return c.doAsk("channeledit", Param{"cid", itoa(channelID)}, Param{"channel_order", itoa(afterID)})
	}
	return c.doAsk("channelmove", Param{"cid", itoa(channelID)}, Param{"cpid", itoa(parentID)}, Param{"order", itoa(afterID)})
}

// ---------------------------------------------------------------- pessoas

// DBClient são os dados que o servidor guarda de quem já passou por ele.
type DBClient struct {
	DatabaseID    int
	UID           string
	Nickname      string
	Description   string
	Created       time.Time
	LastConnected time.Time
	Connections   int
	LastIP        string
}

func dbClient(it map[string]string) DBClient {
	id := atoi(it["cldbid"])
	if id == 0 {
		id = atoi(it["client_database_id"])
	}
	return DBClient{
		DatabaseID: id, UID: it["client_unique_identifier"], Nickname: it["client_nickname"],
		Description: it["client_description"], Created: unixTime(it["client_created"]),
		LastConnected: unixTime(it["client_lastconnected"]), Connections: atoi(it["client_totalconnections"]),
		LastIP: it["client_lastip"],
	}
}

// DBClients lista quem já passou pelo servidor, uma página por vez. total é
// quantas pessoas há ao todo.
func (c *Client) DBClients(start, count int) (people []DBClient, total int, err error) {
	items, err := c.list(BuildCommand("clientdblist", Param{"start", itoa(max(start, 0))}, Param{"duration", itoa(min(max(count, 1), 200))})+" -count", "notifyclientdblist")
	if err != nil {
		return nil, 0, err
	}
	for _, it := range items {
		if p := dbClient(it); p.DatabaseID > 0 {
			people = append(people, p)
		}
		total = atoi(it["count"])
	}
	return people, max(total, len(people)), nil
}

// FindDBClients procura quem já passou pelo servidor por parte do apelido ou,
// com byUID, pela identidade exata. Devolve só os números no banco de dados.
func (c *Client) FindDBClients(text string, byUID bool) ([]int, error) {
	cmd := BuildCommand("clientdbfind", Param{"pattern", "%" + text + "%"})
	if byUID {
		cmd = BuildCommand("clientdbfind", Param{"pattern", text}) + " -uid"
	}
	items, err := c.list(cmd, "notifyclientdbfind")
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, it := range items {
		if id := atoi(it["cldbid"]); id > 0 {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// DBClient devolve os dados guardados de uma pessoa.
func (c *Client) DBClient(databaseID int) (DBClient, error) {
	// A resposta deste comando vem sem nome.
	items, err := c.ask(BuildCommand("clientdbinfo", Param{"cldbid", itoa(databaseID)}), "", "notifyclientdbinfo")
	if err != nil {
		return DBClient{}, err
	}
	for _, it := range items {
		if p := dbClient(it); p.DatabaseID == databaseID {
			return p, nil
		}
	}
	return DBClient{}, errors.New("o servidor não tem os dados desta pessoa")
}

// SetClientDescription muda a anotação que o servidor guarda de uma pessoa,
// conectada ou não.
func (c *Client) SetClientDescription(databaseID int, text string) error {
	return c.doAsk("clientdbedit", Param{"cldbid", itoa(databaseID)}, Param{"client_description", text})
}

// ---------------------------------------------------------------- banimentos

// Ban é um banimento em vigor. Vale para quem bater com o IP, o apelido ou a
// identidade que estiver preenchido.
type Ban struct {
	ID           int
	IP           string
	Name         string // expressão regular
	UID          string
	MyTSID       string
	LastNickname string // de quem foi banido
	Created      time.Time
	Duration     time.Duration // 0 = para sempre
	Reason       string
	Invoker      string
	Enforcements int // quantas vezes barrou alguém
}

func (c *Client) Bans() ([]Ban, error) {
	items, err := c.list("banlist", "notifybanlist")
	if err != nil {
		return nil, err
	}
	bans := make([]Ban, 0, len(items))
	for _, it := range items {
		seconds, _ := strconv.ParseInt(it["duration"], 10, 64)
		if seconds < 0 || seconds > int64(100*365*24*3600) {
			seconds = 0
		}
		if id := atoi(it["banid"]); id > 0 {
			bans = append(bans, Ban{ID: id, IP: it["ip"], Name: it["name"], UID: it["uid"], MyTSID: it["mytsid"],
				LastNickname: it["lastnickname"], Created: unixTime(it["created"]), Duration: time.Duration(seconds) * time.Second,
				Reason: it["reason"], Invoker: it["invokername"], Enforcements: atoi(it["enforcements"])})
		}
	}
	return bans, nil
}

// AddBan cria um banimento sem depender de a pessoa estar conectada. Pelo
// menos um entre IP, Name e UID tem de estar preenchido.
func (c *Client) AddBan(b Ban) error {
	var params []Param
	for _, p := range []Param{{"ip", b.IP}, {"name", b.Name}, {"uid", b.UID}} {
		if p.Value != "" {
			params = append(params, p)
		}
	}
	if len(params) == 0 {
		return errors.New("informe o IP, o apelido ou a identidade a banir")
	}
	return c.doAsk("banadd", append(params, Param{"time", itoa(int(b.Duration / time.Second))}, Param{"banreason", b.Reason})...)
}

func (c *Client) DeleteBan(id int) error { return c.doAsk("bandel", Param{"banid", itoa(id)}) }

func (c *Client) DeleteAllBans() error { return c.doAsk("bandelall") }

// ---------------------------------------------------------------- chaves de privilégio e senhas temporárias

// PrivilegeKey é uma chave que dá um grupo a quem a usar, uma vez só.
type PrivilegeKey struct {
	Key         string
	Server      bool // de grupo do servidor (senão, de grupo de canal)
	GroupID     int
	ChannelID   int // em que canal, nos grupos de canal
	Created     time.Time
	Description string
}

func (c *Client) PrivilegeKeys() ([]PrivilegeKey, error) {
	items, err := c.list("tokenlist", "notifytokenlist")
	if err != nil {
		return nil, err
	}
	keys := make([]PrivilegeKey, 0, len(items))
	for _, it := range items {
		if it["token"] != "" {
			keys = append(keys, PrivilegeKey{Key: it["token"], Server: it["token_type"] == "0", GroupID: atoi(it["token_id1"]),
				ChannelID: atoi(it["token_id2"]), Created: unixTime(it["token_created"]), Description: it["token_description"]})
		}
	}
	return keys, nil
}

// AddPrivilegeKey cria uma chave (Key e Created são do servidor) e a devolve.
func (c *Client) AddPrivilegeKey(k PrivilegeKey) (string, error) {
	kind, channel := "1", k.ChannelID
	if k.Server {
		kind, channel = "0", 0
	}
	items, err := c.ask(BuildCommand("tokenadd", Param{"tokentype", kind}, Param{"tokenid1", itoa(k.GroupID)},
		Param{"tokenid2", itoa(channel)}, Param{"tokendescription", k.Description}), "notifytokenadd")
	if err != nil {
		return "", err
	}
	if len(items) == 0 || items[0]["token"] == "" {
		return "", errors.New("o servidor não devolveu a chave criada")
	}
	return items[0]["token"], nil
}

func (c *Client) DeletePrivilegeKey(key string) error {
	return c.doAsk("tokendelete", Param{"token", key})
}

// TempPassword é uma senha do servidor que vale por um tempo.
type TempPassword struct {
	Password    string
	Description string
	Creator     string
	Start, End  time.Time
	ChannelID   int // canal em que cai quem a usa (0 = o padrão)
}

func (c *Client) TempPasswords() ([]TempPassword, error) {
	items, err := c.list("servertemppasswordlist", "notifyservertemppasswordlist")
	if err != nil {
		return nil, err
	}
	out := make([]TempPassword, 0, len(items))
	for _, it := range items {
		if it["pw_clear"] != "" {
			out = append(out, TempPassword{Password: it["pw_clear"], Description: it["desc"], Creator: it["nickname"],
				Start: unixTime(it["start"]), End: unixTime(it["end"]), ChannelID: atoi(it["tcid"])})
		}
	}
	return out, nil
}

func (c *Client) AddTempPassword(password, description string, valid time.Duration, channelID int, channelPassword string) error {
	return c.doAsk("servertemppasswordadd", Param{"pw", password}, Param{"desc", description},
		Param{"duration", itoa(int(valid / time.Second))}, Param{"tcid", itoa(channelID)}, Param{"tcpw", HashPassword(channelPassword)})
}

func (c *Client) DeleteTempPassword(password string) error {
	return c.doAsk("servertemppassworddel", Param{"pw", password})
}

// ---------------------------------------------------------------- reclamações

// Complaint é uma reclamação de uma pessoa sobre outra.
type Complaint struct {
	TargetID   int
	TargetName string
	FromID     int
	FromName   string
	Message    string
	Time       time.Time
}

func (c *Client) Complaints() ([]Complaint, error) {
	items, err := c.list("complainlist", "notifycomplainlist")
	if err != nil {
		return nil, err
	}
	out := make([]Complaint, 0, len(items))
	for _, it := range items {
		if id := atoi(it["tcldbid"]); id > 0 {
			out = append(out, Complaint{TargetID: id, TargetName: it["tname"], FromID: atoi(it["fcldbid"]), FromName: it["fname"],
				Message: it["message"], Time: unixTime(it["timestamp"])})
		}
	}
	return out, nil
}

func (c *Client) AddComplaint(targetID int, message string) error {
	return c.doAsk("complainadd", Param{"tcldbid", itoa(targetID)}, Param{"message", message})
}

func (c *Client) DeleteComplaint(targetID, fromID int) error {
	return c.doAsk("complaindel", Param{"tcldbid", itoa(targetID)}, Param{"fcldbid", itoa(fromID)})
}

// DeleteComplaints apaga todas as reclamações sobre uma pessoa.
func (c *Client) DeleteComplaints(targetID int) error {
	return c.doAsk("complaindelall", Param{"tcldbid", itoa(targetID)})
}

// ---------------------------------------------------------------- registro

// LogLine é uma linha do registro do servidor.
type LogLine struct {
	Time  time.Time // zero = a linha não segue o formato conhecido
	Level string    // INFO, WARNING, ERROR…
	Area  string    // de que parte do servidor
	Text  string
}

// ServerLog lê o registro do servidor do mais novo para o mais antigo, até 100
// linhas por vez. before é o next da página anterior (0 = do fim); next 0 =
// não há mais.
func (c *Client) ServerLog(before int64) (lines []LogLine, next int64, err error) {
	params := []Param{{"lines", "100"}, {"reverse", "1"}, {"instance", "0"}}
	if before > 0 {
		params = append(params, Param{"begin_pos", strconv.FormatInt(before, 10)})
	}
	items, err := c.list(BuildCommand("logview", params...), "notifyserverlog")
	if err != nil {
		return nil, 0, err
	}
	for _, it := range items {
		if l, ok := it["l"]; ok && l != "" {
			lines = append(lines, parseLogLine(l))
		}
		next, _ = strconv.ParseInt(it["last_pos"], 10, 64)
	}
	if next < 0 || before > 0 && next >= before {
		next = 0
	}
	return lines, next, nil
}

func parseLogLine(l string) LogLine {
	parts := strings.SplitN(l, "|", 5) // data|nível|parte|servidor|texto
	if len(parts) == 5 {
		if t, err := time.Parse("2006-01-02 15:04:05.999999", strings.TrimSpace(parts[0])); err == nil {
			return LogLine{Time: t, Level: strings.TrimSpace(parts[1]), Area: strings.TrimSpace(parts[2]), Text: strings.TrimSpace(parts[4])}
		}
	}
	return LogLine{Text: l}
}
