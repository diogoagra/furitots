# Uso diário e administração

O que o app faz além da voz: atalhos, identidades, moderação, administração do
servidor, arquivos, ícones e onde ficam os dados.

## Recursos do dia a dia

- **Apertar para falar e atalhos globais** (`hotkey/`): funcionam com o app em
  segundo plano, pelos atalhos globais do macOS (não pedem permissão de
  Acessibilidade). Limite do sistema: precisa ser uma tecla de função ou uma
  combinação com Ctrl/Alt/Cmd — tecla modificadora sozinha e botão do mouse
  não dá.
- **Dispositivos de áudio** escolhidos por nome; **volume por pessoa** (até
  400%), "mutar só para mim" e **contatos** (amigo/bloqueado) ficam guardados
  pela identidade de cada pessoa.
- **Favoritos** e **reconexão automática**: quando a conexão cai, tenta de
  novo com espera crescente e volta ao canal em que você estava; não insiste
  se você foi expulso ou banido.
- **Identidades**: várias, como no TeamSpeak 3 (Ajustes → Identidades): criar,
  renomear, escolher a padrão, apagar, exportar e importar — também o `.ini`
  exportado pelo cliente TeamSpeak 3 (Ferramentas → Identidades), de onde vêm o
  nome e o apelido. A janela de conexão e cada favorito podem usar uma
  identidade diferente da padrão. Servidores TeamSpeak 6 mostram um UID mais
  longo (SHA-256 da mesma chave) que o do TS3 (SHA-1); os Ajustes mostram os
  dois. Também: aumentar o nível de segurança; a chave de privilégio fica em
  Ajustes → Conexão.
- **Sobre** (botão "i" da barra, ao lado dos Ajustes, ou Ajuda → Sobre): a
  versão do app, o autor, a licença e os créditos.
- **Versão**: entre clientes Furito a versão aparece como "Furito TS 1.4.0".
  Para o servidor e para os clientes oficiais continua "3.?.? [Build:
  5680278000] Linux": o servidor confere a assinatura da TeamSpeak sobre a
  versão e recusa qualquer outro texto ("client is modified").
- **Histórico** das conversas de canal e de servidor é
  salvo por servidor em `~/Library/Application Support/FuritoTS/history/`.
- **Moderação**: mover, expulsar (canal/servidor), banir, cutucar, dar e pedir
  a palavra. Uma cutucada recebida abre uma janela, toca o aviso sonoro e
  aparece no registro do servidor; em Ajustes → Conexão dá para desligar a
  janela e ficar só com o som e o registro.
- **Canais**: criar, editar e apagar, pelo botão direito. Arraste um canal na
  árvore para mudar a ordem ou o canal pai (o app pergunta antes); arraste uma
  pessoa para movê-la.
- **Grupos, permissões e o resto do servidor**: ver [Administrar o
  servidor](#administrar-o-servidor).
- **Sussurro** para um cliente ou um canal; **arquivos do canal** (listar,
  baixar, enviar, criar pasta, apagar).

Cada ação espera a confirmação do servidor e mostra o erro dele em vez de
falhar em silêncio. Quando falta uma permissão, a mensagem diz qual.

As janelas internas (Ajustes, Favoritos, cutucada, administração…) são painéis
dentro da janela do app: arrastam pelo título, sempre cabem na janela (o miolo
rola; título e botões ficam à vista) e voltam ao centro a cada abertura.

Os **Ajustes** têm uma aba por assunto — Áudio, Atalhos, Conexão,
Privacidade, Tela e Identidades — e reabrem na última aba usada. O que mexe
no som enquanto você fala (supressão de ruído, sensibilidade, cancelamento de
eco, avisos sonoros) fica no painel do microfone, junto do medidor; a aba
Áudio tem um botão que leva até ele.

## Vários servidores ao mesmo tempo

Cada servidor fica numa aba. A barra de abas aparece quando há duas ou mais.

![Dois servidores em abas: o da esquerda tem o microfone e uma mensagem não lida](img/abas.png)

- **Abrir:** na janela de conexão, marque "Em nova aba" (ou Conexões →
  Conectar em nova aba…, Cmd/Ctrl+T); nos favoritos, "Conectar em nova aba".
  Sem isso, conectar troca o servidor da aba atual, como sempre foi. Uma aba
  desconectada é reaproveitada, para não sobrar aba vazia.
- **Trocar:** clique na aba, Ctrl+Tab e Ctrl+Shift+Tab, Cmd/Ctrl+1…9, ou
  Conexões → Próxima aba / Aba anterior. Cada aba guarda a sua seleção, o seu
  bate-papo e o rascunho da mensagem.
- **Fechar a aba** (o × dela, clique do meio, ou Conexões → Fechar aba) sai
  daquele servidor, pedindo confirmação se você está conectado. A última aba
  não some: fica desconectada.
- **Ouvir:** todas as abas tocam ao mesmo tempo. "Silenciar este servidor", no
  menu da aba, cala um servidor sem sair dele; ele mostra você com os
  alto-falantes mutados.
- **Falar:** em um servidor por vez, o da aba com o ícone do microfone. A
  primeira conexão fica com o microfone e uma aba nova não o toma: para falar
  em outro servidor, clique no microfone esmaecido da aba dele (ou "Falar
  neste servidor", no menu da aba). Nos
  servidores em que você não fala, os outros veem o seu microfone como
  desativado. Se você sair do servidor em que falava, o microfone só muda
  sozinho quando sobra um único servidor; com dois ou mais, a barra de estado
  avisa e a escolha é sua — assim a sua voz nunca vai para um servidor que
  você não escolheu. O soundboard e o apertar para falar acompanham o
  microfone.
- **Mutar o microfone, mutar os alto-falantes e ausente** valem para todos os
  servidores de uma vez.
- **Avisos sonoros:** a aba à vista toca todos. Das outras só toca o que é com
  você: cutucada, ser movido, expulso ou banido, a conexão cair ou voltar.
- **Mensagens:** o que chega no bate-papo de uma aba fora da vista aparece
  como contador na aba.
- **De cada aba:** identidade, reconexão automática, histórico, sussurro,
  gravação da conversa (uma por vez; grava as vozes daquele servidor e a sua
  enquanto você fala nele) e compartilhamento de tela.

## Ícone na barra de menus e na bandeja

O app põe um ícone na barra de menus do macOS ou na bandeja do Windows, ao
lado do relógio. Ele mostra o que está acontecendo sem precisar da janela:

| Ícone | Quer dizer |
|---|---|
| Fone apagado (cinza no Windows) | Sem conexão |
| Fone | Conectado, em silêncio |
| Fone com barras de som (verde no Windows) | A sua voz está sendo transmitida |
| Microfone riscado | Microfone mutado |
| Fone riscado | Alto-falantes mutados |

No menu do ícone: abrir a janela, a que servidor você está conectado, mutar o
microfone, mutar os alto-falantes, ficar ausente (sem mensagem) e sair. No
Windows, o clique com o botão esquerdo abre a janela direto.

**Fechar a janela não encerra o app:** a conexão e o microfone seguem ligados,
e o app volta pelo ícone (ou pelo Dock). Para sair de vez, use "Sair do Furito
TS" no menu do ícone, Cmd+Q no macOS ou Conexões → Sair no Windows. Se preferir
que fechar a janela encerre o app, desmarque a opção em Ajustes → Conexão → *Ao
fechar a janela*.

## Administrar o servidor

Botão direito no nome do servidor → *Administrar servidor…*, ou o mesmo item no menu
Conexões. Tudo fica numa janela só:

![A janela de administração na seção de grupos, com as permissões do grupo Normal](img/administrar.png)

| Seção | O que dá para fazer |
|---|---|
| Servidor | Nome, ícone, senha, vagas, boas-vindas, aviso ao entrar, banner, botão, segurança, proteção contra excesso de comandos, grupos padrão, cotas e o que o servidor registra |
| Grupos do servidor, Grupos de canal | Criar, copiar, renomear, apagar, trocar o ícone e a ordem (arrastando); as permissões; quem está no grupo |
| Canais | *Quem pode* entrar, ver, falar, baixar, enviar, editar e apagar, escolhendo pelos grupos; ou todas as permissões do canal |
| Ícones | Enviar (PNG, JPG ou GIF, reduzidos para 16×16), ver onde cada um é usado, apagar |
| Pessoas | Quem já passou pelo servidor, mesmo desconectado: grupos, anotação, permissões e *Por que pode ou não* |
| Banimentos | Ver, desfazer e criar, por identidade, IP ou apelido |
| Chaves e senhas | Chaves de privilégio e senhas temporárias do servidor |
| Reclamações, Registro | Ler e apagar as reclamações; ler e filtrar o registro do servidor |

- **O que você não pode fazer aparece esmaecido**, e a linha no pé da janela diz
  qual permissão falta. O servidor não informa todas as permissões: as que ele
  não informa ficam acesas e, se faltarem, a recusa diz o nome.
- **Permissões salvam na hora**; as configurações do servidor só com *Salvar*,
  e a janela pergunta antes de descartar mudanças.
- **A janela fica presa ao servidor em que foi aberta** (o nome está no
  título). Trocar de aba não muda o que está sendo editado.
- **Por que pode ou não**, na ficha de uma pessoa conectada ou não, mostra de
  onde vem cada permissão dela num canal: do grupo, do canal ou dela mesma.
- **Atalhos pelo botão direito**: num canal, *Permissões do canal…* e *Ícone…*;
  numa pessoa, *Permissões…*, *Ícone…*, *Anotação…* e *Reclamar…*.
- O que não tem volta pede confirmação e diz a consequência: apagar um grupo
  com gente dentro, apagar um ícone em uso, sair do próprio grupo, mudar uma
  permissão que tiraria o seu acesso. Para limpar todos os banimentos é preciso
  digitar o nome do servidor.
- Chaves, senhas temporárias e o último IP de uma pessoa só aparecem com um
  clique.

O **aviso ao entrar**, o **botão do servidor** e o **banner de canal** também
são mostrados a quem entra. As imagens deles seguem a regra das imagens de fora
(abaixo).

## Ícones, avatares e descrições

- Os ícones à direita do apelido (grupo do canal, grupos do servidor, ícone do
  cliente) são imagens guardadas no servidor, baixadas pela transferência de
  arquivos do TeamSpeak (`ts3/filetransfer.go`, porta TCP 30033 por padrão) e
  guardadas em `~/Library/Application Support/FuritoTS/icons/`.
- Descrições de canal mostram `[img]` como imagem, além de `[center]`,
  `[size]`, `[hr]` e listas. Buscar uma imagem mostra o seu endereço IP ao
  site que a hospeda, então ela não carrega sozinha: aparece um marcador
  ("Imagem de *site* — clique para carregar"), e "Carregar sempre as imagens
  deste servidor" libera o servidor de uma vez. Em Ajustes → Privacidade →
  *Imagens de fora* dá para carregar sempre (como o cliente original) ou
  nunca. Em mensagens e cutucadas, `[img]` vira só o endereço. Os motivos
  estão em [seguranca.md](seguranca.md).
- **Avatares**: quem tem um avatar aparece com ele nas informações do cliente
  (bloco "Avatar", desenhado como as imagens das descrições). O servidor avisa
  que o cliente tem avatar por uma marca (`client_flag_avatar`, o MD5 do
  arquivo); a imagem é baixada do servidor, pela transferência de arquivos,
  só quando as informações da pessoa são abertas, e fica guardada em
  `avatars/` na pasta de dados — quando a pessoa troca o avatar, a marca muda
  e a imagem nova é buscada. O app só mostra avatares; ainda não tem como
  definir o seu.

## Dados locais

- Identidades: `~/.ts_furito_identity.json` (não apague: são as chaves que os servidores usam para reconhecer você). O arquivo do formato antigo, de uma identidade só, é convertido na primeira abertura e fica copiado em `~/.ts_furito_identity.json.v1`.
- Registro: `furito.log` na mesma pasta dos ajustes (no Windows,
  `%AppData%\FuritoTS\furito.log`): passos da abertura, erros e panes.
  Se o app não abrir, o motivo está nele; no Windows também aparece numa caixa
  de mensagem.
- Scripts: `scripts.json`, na mesma pasta dos ajustes (o código de cada script e se está ligado).
- Ajustes: `~/Library/Application Support/FuritoTS/settings.json`. Não guarda senhas de servidor nem de canal; guarda, se configurada, a senha do servidor de retransmissão (TURN) do compartilhamento de tela.
