package ts3

import "strings"

// PermText é uma permissão do TeamSpeak explicada em português.
type PermText struct {
	Name     string
	Text     string
	Category string
	// Reported: o servidor nos diz se a temos (OwnPermissions).
	Reported bool
}

// PermOther é a categoria das permissões que o servidor conhece e nós não.
const PermOther = "Outras"

// permTable traz as permissões do TeamSpeak 6 na ordem em que o servidor as
// lista, separadas pelas categorias do cliente original. O servidor só manda o
// nome técnico e uma descrição em inglês; o que não estiver aqui aparece em
// PermOther, com o texto dele.
//
// O + marca as que o servidor informa a quem está conectado, isto é, as que
// ligam e desligam botões no cliente original. A lista foi medida num TS6
// (6.0.0-beta15.1), dando a uma pessoa todas as permissões possíveis: as sem +
// nunca vieram.
const permTable = `
# Instância: informações
b_serverinstance_help_view|Ver a ajuda dos comandos ServerQuery
b_serverinstance_info_view|Ver informações da instância
b_serverinstance_virtualserver_list|Listar os servidores virtuais
b_serverinstance_binding_list|Listar os endereços IP em uso pela instância
b_serverinstance_permission_list|Listar as permissões que existem
b_serverinstance_permission_find|Procurar onde uma permissão foi atribuída
# Instância: servidores virtuais
b_virtualserver_create|Criar servidores virtuais
b_virtualserver_delete|Apagar servidores virtuais
b_virtualserver_start_any|Ligar qualquer servidor virtual
b_virtualserver_stop_any|Desligar qualquer servidor virtual
b_virtualserver_change_machine_id|Mudar o identificador de máquina de um servidor
b_virtualserver_change_template|Mudar os valores padrão dos novos servidores
# Instância: administração
b_serverquery_login|Entrar pelo ServerQuery
b_serverquery_login_create|Criar acessos ServerQuery
b_serverquery_login_delete|Apagar acessos ServerQuery
b_serverquery_login_list|Listar acessos ServerQuery
b_serverinstance_textmessage_send|Mandar mensagem a todos os servidores virtuais
b_serverinstance_log_view|Ver o registro da instância
b_serverinstance_log_add|Escrever no registro da instância
b_serverinstance_stop|Desligar a instância inteira
b_serverinstance_licensesign_message|Assinar mensagens com a chave da licença
# Instância: configurações
b_serverinstance_modify_settings|Mudar as configurações da instância
b_serverinstance_modify_querygroup|Editar os grupos ServerQuery
b_serverinstance_modify_templates|Editar os grupos modelo
# Servidor: informações
b_virtualserver_select|Selecionar um servidor virtual
b_virtualserver_info_view|Ver informações do servidor
+b_virtualserver_connectioninfo_view|Ver informações de conexão do servidor
b_virtualserver_channel_list|Listar os canais
b_virtualserver_channel_search|Procurar canais
b_virtualserver_client_list|Listar quem está conectado
b_virtualserver_client_search|Procurar quem está conectado
+b_virtualserver_client_dblist|Listar quem já passou pelo servidor
b_virtualserver_client_dbsearch|Procurar quem já passou pelo servidor
b_virtualserver_client_dbinfo|Ver os dados guardados de uma pessoa
b_virtualserver_permission_find|Procurar onde uma permissão foi atribuída neste servidor
b_virtualserver_custom_search|Procurar por campos personalizados
# Servidor: administração
b_virtualserver_start|Ligar o próprio servidor
b_virtualserver_stop|Desligar o próprio servidor
+b_virtualserver_token_list|Ver as chaves de privilégio
+b_virtualserver_token_add|Criar chaves de privilégio
+b_virtualserver_token_use|Usar uma chave de privilégio
+b_virtualserver_token_delete|Apagar chaves de privilégio
+b_virtualserver_apikey_add|Criar chaves de API
+b_virtualserver_apikey_manage|Administrar as chaves de API
+b_virtualserver_log_view|Ver o registro do servidor
b_virtualserver_log_add|Escrever no registro do servidor
b_virtualserver_join_ignore_password|Entrar no servidor sem a senha
b_virtualserver_notify_register|Assinar avisos do servidor
b_virtualserver_notify_unregister|Cancelar avisos do servidor
b_virtualserver_snapshot_create|Criar cópias do servidor
b_virtualserver_snapshot_deploy|Restaurar cópias do servidor
b_virtualserver_permission_reset|Voltar todas as permissões ao padrão de fábrica
b_virtualserver_canonical_name_manage|Administrar o nome canônico do servidor
# Servidor: configurações
+b_virtualserver_modify_name|Mudar o nome do servidor
+b_virtualserver_modify_welcomemessage|Mudar a mensagem de boas-vindas
+b_virtualserver_modify_maxclients|Mudar o número de vagas
+b_virtualserver_modify_reserved_slots|Mudar as vagas reservadas
+b_virtualserver_modify_password|Mudar a senha do servidor
+b_virtualserver_modify_default_servergroup|Mudar o grupo de servidor padrão
+b_virtualserver_modify_default_channelgroup|Mudar o grupo de canal padrão
+b_virtualserver_modify_default_channeladmingroup|Mudar o grupo dado a quem cria um canal
+b_virtualserver_modify_channel_forced_silence|Mudar o silêncio em canais cheios
+b_virtualserver_modify_complain|Mudar as regras de reclamações
+b_virtualserver_modify_antiflood|Mudar a proteção contra excesso de comandos
+b_virtualserver_modify_ft_settings|Mudar as transferências de arquivos
+b_virtualserver_modify_ft_quotas|Mudar as cotas de transferência
+b_virtualserver_modify_hostmessage|Mudar o aviso ao entrar
+b_virtualserver_modify_hostbanner|Mudar o banner
+b_virtualserver_modify_hostbutton|Mudar o botão do servidor
+b_virtualserver_modify_port|Mudar a porta do servidor
+b_virtualserver_modify_autostart|Mudar o início automático do servidor
+b_virtualserver_modify_needed_identity_security_level|Mudar o nível de segurança exigido
+b_virtualserver_modify_priority_speaker_dimm_modificator|Mudar o quanto a voz prioritária abaixa as outras
+b_virtualserver_modify_log_settings|Mudar o que o servidor registra
b_virtualserver_modify_min_client_version|Mudar a versão mínima de cliente
+b_virtualserver_modify_icon_id|Mudar o ícone do servidor
+b_virtualserver_modify_weblist|Mudar a presença na lista pública de servidores
+b_virtualserver_modify_codec_encryption_mode|Mudar a criptografia da voz
+b_virtualserver_modify_temporary_passwords|Administrar as senhas temporárias de todos
+b_virtualserver_modify_temporary_passwords_own|Administrar as próprias senhas temporárias
+b_virtualserver_modify_channel_temp_delete_delay_default|Mudar o tempo até apagar canais temporários
+b_virtualserver_modify_nickname|Mudar os apelidos do servidor
+b_virtualserver_modify_integrations|Mudar as integrações
b_virtualserver_modify_mytsid_connect|Mudar a exigência de conta myTeamSpeak
# Canal: informações
i_channel_min_depth|Nível mínimo da árvore em que pode criar canais
i_channel_max_depth|Nível máximo da árvore em que pode criar canais
b_channel_group_inheritance_end|Não herdar o grupo de canal do canal pai
i_channel_permission_modify_power|Poder de mudar permissões de canais
i_channel_needed_permission_modify_power|Poder exigido para mudar as permissões do canal
b_channel_info_view|Ver informações de canais
# Canal: criar
+b_channel_create_child|Criar subcanais
+b_channel_create_permanent|Criar canais permanentes
+b_channel_create_semi_permanent|Criar canais semipermanentes
+b_channel_create_temporary|Criar canais temporários
+b_channel_create_with_topic|Criar canais com tópico
+b_channel_create_with_description|Criar canais com descrição
+b_channel_create_with_password|Criar canais com senha
+b_channel_create_with_banner|Criar canais com banner
+b_channel_create_modify_with_codec_opusvoice|Usar o codec Opus Voz em canais
+b_channel_create_modify_with_codec_opusmusic|Usar o codec Opus Música em canais
+i_channel_create_modify_with_codec_maxquality|Qualidade máxima do codec de canais
+i_channel_create_modify_with_codec_latency_factor_min|Fator mínimo de latência do codec de canais
+b_channel_create_with_maxclients|Criar canais com limite de pessoas
+b_channel_create_with_maxfamilyclients|Criar canais com limite de pessoas somando os subcanais
+b_channel_create_with_sortorder|Escolher a posição ao criar canais
+b_channel_create_with_default|Criar o canal padrão
+b_channel_create_with_needed_talk_power|Criar canais moderados (com poder de fala exigido)
+b_channel_create_modify_with_force_password|Só poder criar canais com senha
+i_channel_create_modify_with_temp_delete_delay|Tempo máximo até apagar canais temporários (segundos)
# Canal: modificar
b_channel_modify_parent|Mover canais para outro canal pai
+b_channel_modify_make_default|Tornar um canal o padrão
+b_channel_modify_make_permanent|Tornar um canal permanente
+b_channel_modify_make_semi_permanent|Tornar um canal semipermanente
+b_channel_modify_make_temporary|Tornar um canal temporário
+b_channel_modify_name|Mudar o nome de canais
+b_channel_modify_topic|Mudar o tópico de canais
+b_channel_modify_description|Mudar a descrição de canais
+b_channel_modify_password|Mudar a senha de canais
+b_channel_modify_banner|Mudar o banner de canais
+b_channel_modify_codec|Mudar o codec de canais
+b_channel_modify_codec_quality|Mudar a qualidade do codec de canais
+b_channel_modify_codec_latency_factor|Mudar o fator de latência do codec de canais
+b_channel_modify_maxclients|Mudar o limite de pessoas de canais
+b_channel_modify_maxfamilyclients|Mudar o limite de pessoas somando os subcanais
+b_channel_modify_sortorder|Mudar a ordem dos canais
+b_channel_modify_needed_talk_power|Mudar o poder de fala exigido em canais
i_channel_modify_power|Poder de modificar canais
i_channel_needed_modify_power|Poder exigido para modificar o canal
+b_channel_modify_make_codec_encrypted|Mudar a criptografia da voz de canais
+b_channel_modify_temp_delete_delay|Mudar o tempo até apagar um canal temporário
+b_channel_modify_ft_quotas|Mudar as cotas de arquivos de canais
# Canal: apagar
+b_channel_delete_permanent|Apagar canais permanentes
+b_channel_delete_semi_permanent|Apagar canais semipermanentes
+b_channel_delete_temporary|Apagar canais temporários
+b_channel_delete_flag_force|Apagar canais com gente dentro
i_channel_delete_power|Poder de apagar canais
i_channel_needed_delete_power|Poder exigido para apagar o canal
# Canal: acesso
b_channel_join_permanent|Entrar em canais permanentes
b_channel_join_semi_permanent|Entrar em canais semipermanentes
b_channel_join_temporary|Entrar em canais temporários
+b_channel_join_ignore_password|Entrar em canais sem a senha
+b_channel_join_ignore_maxclients|Entrar em canais cheios
i_channel_join_power|Poder de entrar em canais
i_channel_needed_join_power|Poder exigido para entrar no canal
i_channel_subscribe_power|Poder de ver quem está em outros canais
i_channel_needed_subscribe_power|Poder exigido para ver quem está no canal
i_channel_description_view_power|Poder de ver a descrição de canais
i_channel_needed_description_view_power|Poder exigido para ver a descrição do canal
# Grupos: informações
i_icon_id|Ícone
+i_max_icon_filesize|Tamanho máximo dos ícones que pode enviar (bytes)
+b_icon_manage|Enviar e apagar ícones do servidor
b_group_is_permanent|O grupo fica guardado depois que a pessoa sai
i_group_auto_update_type|Tipo de atualização automática do grupo
i_group_auto_update_max_value|Valor máximo da atualização automática do grupo
i_group_sort_id|Ordem do grupo
i_group_show_name_in_tree|Mostrar o nome do grupo na árvore
+b_virtualserver_servergroup_list|Listar os grupos do servidor
+b_virtualserver_servergroup_permission_list|Ver as permissões dos grupos do servidor
+b_virtualserver_servergroup_client_list|Ver quem está nos grupos do servidor
+b_virtualserver_channelgroup_list|Listar os grupos de canal
+b_virtualserver_channelgroup_permission_list|Ver as permissões dos grupos de canal
+b_virtualserver_channelgroup_client_list|Ver quem está nos grupos de canal
+b_virtualserver_client_permission_list|Ver as permissões de pessoas
+b_virtualserver_channel_permission_list|Ver as permissões de canais
+b_virtualserver_channelclient_permission_list|Ver as permissões de pessoas em canais
# Grupos: criar
+b_virtualserver_servergroup_create|Criar grupos do servidor
+b_virtualserver_channelgroup_create|Criar grupos de canal
# Grupos: modificar
+i_group_modify_power|Poder de modificar grupos
i_group_needed_modify_power|Poder exigido para modificar o grupo
+i_group_member_add_power|Poder de pôr pessoas em grupos
i_group_needed_member_add_power|Poder exigido para pôr pessoas no grupo
+i_group_member_remove_power|Poder de tirar pessoas de grupos
i_group_needed_member_remove_power|Poder exigido para tirar pessoas do grupo
+i_permission_modify_power|Poder de mudar permissões
b_permission_modify_power_ignore|Mudar qualquer permissão, sem conferir o poder
# Grupos: apagar
+b_virtualserver_servergroup_delete|Apagar grupos do servidor
+b_virtualserver_channelgroup_delete|Apagar grupos de canal
# Pessoas: informações
i_client_permission_modify_power|Poder de mudar permissões de pessoas
i_client_needed_permission_modify_power|Poder exigido para mudar as permissões da pessoa
i_client_max_clones_uid|Conexões extras com a mesma identidade
i_client_max_idletime|Tempo máximo sem atividade (segundos)
+i_client_max_avatar_filesize|Tamanho máximo do avatar (bytes)
+i_client_max_channel_subscriptions|Máximo de canais que pode acompanhar
b_client_is_priority_speaker|Ter voz prioritária
b_client_skip_channelgroup_permissions|Ignorar as permissões dos grupos de canal
b_client_force_push_to_talk|Obrigar a apertar para falar
b_client_ignore_bans|Não ser afetado por banimentos
b_client_ignore_antiflood|Não ser barrado por excesso de comandos
b_client_use_reserved_slot|Usar as vagas reservadas
+b_client_use_channel_commander|Ser comandante do canal
+b_client_request_talker|Pedir a palavra
+b_client_avatar_delete_other|Apagar o avatar de outras pessoas
b_client_is_sticky|Ficar preso ao canal em que está
b_client_ignore_sticky|Não ficar preso a um canal
# Pessoas: administração
b_client_info_view|Ver informações de pessoas
+b_client_permissionoverview_view|Ver o resumo de permissões de qualquer pessoa
+b_client_permissionoverview_own|Ver o resumo das próprias permissões
b_client_remoteaddress_view|Ver o endereço IP das pessoas
+i_client_serverquery_view_power|Poder de ver clientes ServerQuery
i_client_needed_serverquery_view_power|Poder exigido para ver este cliente ServerQuery
b_client_custom_info_view|Ver campos personalizados
i_client_kick_from_server_power|Poder de expulsar do servidor
i_client_needed_kick_from_server_power|Poder exigido para expulsar a pessoa do servidor
i_client_kick_from_channel_power|Poder de expulsar do canal
i_client_needed_kick_from_channel_power|Poder exigido para expulsar a pessoa do canal
i_client_ban_power|Poder de banir
i_client_needed_ban_power|Poder exigido para banir a pessoa
i_client_move_power|Poder de mover pessoas
i_client_needed_move_power|Poder exigido para mover a pessoa
i_client_complain_power|Poder de reclamar de pessoas
i_client_needed_complain_power|Poder exigido para reclamar da pessoa
+b_client_complain_list|Ver as reclamações
b_client_complain_delete_own|Apagar as próprias reclamações
b_client_complain_delete|Apagar qualquer reclamação
+b_client_ban_list|Ver os banimentos
+b_client_ban_create|Criar banimentos
+b_client_ban_delete_own|Desfazer os próprios banimentos
+b_client_ban_delete|Desfazer qualquer banimento
+i_client_ban_max_bantime|Tempo máximo de um banimento (segundos)
# Pessoas: conversa e voz
b_channel_textmessage_delete|Apagar mensagens do canal
i_client_private_textmessage_power|Poder de mandar mensagem particular
i_client_needed_private_textmessage_power|Poder exigido para mandar mensagem particular à pessoa
+b_client_server_textmessage_send|Escrever no chat do servidor
+b_client_channel_textmessage_send|Escrever no chat do canal
+b_client_offline_textmessage_send|Mandar mensagens a quem está offline
i_client_talk_power|Poder de fala
i_client_needed_talk_power|Poder de fala exigido
i_client_poke_power|Poder de cutucar
i_client_needed_poke_power|Poder exigido para cutucar a pessoa
+b_client_set_flag_talker|Dar a palavra em canais moderados
i_client_whisper_power|Poder de sussurrar
i_client_needed_whisper_power|Poder exigido para sussurrar à pessoa
# Pessoas: modificar
+b_client_modify_description|Mudar a descrição de outras pessoas
+b_client_modify_own_description|Mudar a própria descrição
b_client_modify_dbproperties|Mudar os dados guardados de uma pessoa
b_client_delete_dbproperties|Apagar os dados guardados de uma pessoa
+b_client_create_modify_serverquery_login|Criar ou mudar o próprio acesso ServerQuery
# Arquivos
+b_ft_ignore_password|Ver arquivos de canais sem a senha
b_ft_transfer_list|Ver as transferências em andamento
i_ft_file_upload_power|Poder de enviar arquivos
i_ft_needed_file_upload_power|Poder exigido para enviar arquivos
i_ft_file_download_power|Poder de baixar arquivos
i_ft_needed_file_download_power|Poder exigido para baixar arquivos
i_ft_file_delete_power|Poder de apagar arquivos
i_ft_needed_file_delete_power|Poder exigido para apagar arquivos
i_ft_file_rename_power|Poder de renomear arquivos
i_ft_needed_file_rename_power|Poder exigido para renomear arquivos
+i_ft_file_browse_power|Poder de ver a lista de arquivos
i_ft_needed_file_browse_power|Poder exigido para ver a lista de arquivos
i_ft_directory_create_power|Poder de criar pastas
i_ft_needed_directory_create_power|Poder exigido para criar pastas
+i_ft_quota_mb_download_per_client|Cota de download por pessoa (MB)
+i_ft_quota_mb_upload_per_client|Cota de envio por pessoa (MB)
i_ft_storage_mb_per_client|Espaço para arquivos por pessoa (MB)
i_ft_max_file_size_mb|Tamanho máximo de cada arquivo enviado (MB)
`

var permTexts, permOrder = parsePermTable(permTable)

func parsePermTable(table string) (map[string]PermText, []string) {
	texts, order := make(map[string]PermText), []string{}
	category := PermOther
	for _, line := range strings.Split(table, "\n") {
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			category = rest
			continue
		}
		if name, text, ok := strings.Cut(line, "|"); ok {
			name, reported := strings.CutPrefix(name, "+")
			texts[name] = PermText{Name: name, Text: text, Category: category, Reported: reported}
			order = append(order, name)
		}
	}
	return texts, order
}

// DescribePermission explica uma permissão em português; ok = false quando
// ela não está na tabela.
func DescribePermission(name string) (PermText, bool) {
	t, ok := permTexts[name]
	return t, ok
}

// grantPrefix abre o nome da permissão que guarda, num grupo, o poder exigido
// de quem quiser mudar outra: i_needed_modify_power_client_ban_power é o poder
// exigido para mudar i_client_ban_power. O servidor não as lista no catálogo.
const grantPrefix = "i_needed_modify_power_"

// IsGrantPermission diz se name é o poder exigido para mudar outra permissão.
func IsGrantPermission(name string) bool { return strings.HasPrefix(name, grantPrefix) }
