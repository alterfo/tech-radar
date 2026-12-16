package main

func methodologyBody() string {
	return methodologyBodyFor(langRU)
}

func methodologyBodyFor(l locale) string {
	if l == langET {
		return `
<p class="method-lede">Hinnang räägib tehnoloogia osakaalu muutusest ühes valdkonnas. See pole ennustus: „kaob kasutusest“ saab ka enamik, kui selle osakaal langes 5 p.p.</p>
<h3>Arv</h3>
<p>Osakaal = 100 × repositooriumid, kus on tehnoloogia / repositooriumid, kus on selle ökosüsteemi manifest. Repositooriumi arvestatakse üks kord, isegi kui tehnoloogia on mitmes selle manifestis. JS ja TS on üks ökosüsteem, Go-ga see ei segune. Tootja ei lähe oma tehnoloogia lugejasse. Tehnoloogiad, mille nimetaja on väiksem kui 3, baasi ei jõua.</p>
<div class="formula"><code>Δ = osakaal(lõpp) − osakaal(algus)</code><span>protsendipunktides, mitte protsentides</span></div>
<p>Koodi osakaal — sama valem, kuid repositooriumide järele, kus selle akna otsas oli lähtekoodi valim. Kuupäeval loetakse kuni 24 faili repositooriumi kohta. Valimit pole — punkti pole: see pole null.</p>
<p>Lävendit kontrollitakse ümardamata arvude järgi. Tabelis on protsendid ja Δ ümardatud, seepärast Δ võib ümardatud veergude vahest erineda 1 p.p.</p>
<h3>Lävendid järjekorras</h3>
<ol>
<li><strong>kaob vaikselt</strong>: <code>ImpDenom ≥ 3</code>, <code>ImpGrowth ≤ −5</code>, <code>Growth &gt; −5</code>. Manifest püsib, impordid koodis langevad.</li>
<li><strong>kaob kasutusest</strong>: <code>Growth ≤ −5</code>. Absoluutne osakaal pole tähtis: 100% → 75% on −25 p.p. ja ka „kaob kasutusest“.</li>
<li><strong>standard</strong>: <code>End ≥ 50%</code> ja <code>Growth &gt; −5</code>, kui „kaob vaikselt“ ei rakendunud.</li>
<li><strong>tuleb peale</strong>: <code>Growth ≥ 8</code> ja <code>End ≥ 10%</code>, kui eelmised reeglid ei rakendunud.</li>
<li><strong>nišš</strong>: ülejäänud.</li>
</ol>
<h3>Asendus</h3>
<p>Ainult „kaob kasutusest“ ja „kaob vaikselt“ jaoks. Kandidaat on teine ID samas <code>eco|slot</code> asukohas, kus <code>Growth ≥ 3</code> ja <code>End ≥ 3%</code>. Valitakse suurim <code>Growth</code>; kui kandidaati pole, asendust ei näidata.</p>
<h3>Punktid graafikul</h3>
<p>Seitse ühtlast kuupäeva <code>from</code>-ist <code>to</code>-ni. Kuupäeval võetakse repositooriumi viimane manifest, mis ei ole hiljem. Importe loetakse ainult esimesel ja viimasel kuupäeval. Otste osakaalud arvestatakse oma nimetajate järgi: kasv on osakaalude vahe, mitte ühe repositooriumirühma nihe.</p>
`
	}
	return `
<p class="method-lede">Вердикт — про изменение доли технологии в одной сфере. Это не прогноз: «выпиливается» получает и большинство, если его доля упала на 5 п.п.</p>
<h3>Число</h3>
<p>Доля = 100 × репозитории с технологией / репозитории с манифестом этой экосистемы. Репозиторий считается один раз, даже если технология есть в нескольких его манифестах. JS и TS — одна экосистема, с Go она не смешивается. Вендор не попадает в числитель собственной технологии. Технологии со знаменателем меньше 3 в базу не попадают.</p>
<div class="formula"><code>Δ = доля(конец) − доля(начало)</code><span>в процентных пунктах, не в процентах</span></div>
<p>Доля в коде — та же формула, но по репозиториям с выборкой исходников на этом конце окна. На дату читается до 24 файлов на репозиторий. Нет выборки — нет точки: это не ноль.</p>
<p>Порог проверяется по неокруглённым числам. В таблице проценты и Δ округлены, поэтому Δ может не совпасть с разностью округлённых столбцов на 1 п.п.</p>
<h3>Пороги, по порядку</h3>
<ol>
<li><strong>уходит тихо</strong>: <code>ImpDenom ≥ 3</code>, <code>ImpGrowth ≤ −5</code>, <code>Growth &gt; −5</code>. Манифест держится, импорты в коде падают.</li>
<li><strong>выпиливается</strong>: <code>Growth ≤ −5</code>. Абсолютная доля не важна: 100% → 75% — это −25 п.п. и тоже «выпиливается».</li>
<li><strong>стандарт</strong>: <code>End ≥ 50%</code> и <code>Growth &gt; −5</code>, если не сработал «уходит тихо».</li>
<li><strong>приходит</strong>: <code>Growth ≥ 8</code> и <code>End ≥ 10%</code>, если не сработали правила выше.</li>
<li><strong>ниша</strong>: остальные.</li>
</ol>
<h3>Замена</h3>
<p>Только для «выпиливается» и «уходит тихо». Кандидат — другой ID в том же <code>eco|slot</code> с <code>Growth ≥ 3</code> и <code>End ≥ 3%</code>. Выбирается максимальный <code>Growth</code>; если кандидата нет, замена не показывается.</p>
<h3>Точки на графике</h3>
<p>Семь равномерных дат от <code>from</code> до <code>to</code>. На дату берётся последний манифест репозитория не позже неё. Импорты читаются только на первой и последней дате. Доли на концах считаются по своим знаменателям: рост — разность долей, а не сдвиг одной группы репозиториев.</p>
`
}
