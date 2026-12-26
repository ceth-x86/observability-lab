# HTML-объяснения

Интерактивные объяснения к урокам курса. Каждый файл самодостаточен: стили и скрипты внутри, сборка не нужна.

GitHub показывает HTML как исходный код. Чтобы увидеть сам урок, открой файл из локального клона в браузере, например `open explain/writebit.html` на macOS.

## Уроки

Неделя 3, SLO и алерты (лучше читать по порядку):

- [user-centered-sli.html](user-centered-sli.html): что считать хорошим и валидным событием и почему отказ исчезает из знаменателя.
- [slo-error-budget.html](slo-error-budget.html): цели по доступности и задержке, бюджет ошибок и цена каждой девятки.
- [burn-rate-alerts.html](burn-rate-alerts.html): откуда берётся порог 14,4 и зачем алерту два окна.
- [slo-windows-missing-data.html](slo-windows-missing-data.html): окна измерения, пропавшие и опоздавшие данные.

Неделя 12, сжатие временных рядов и колоночные кодировки (лучше читать по порядку):

- [integer-timestamp-encoding.html](integer-timestamp-encoding.html): первая и вторая разности меток времени, varint и zigzag.
- [zigzag-encode-decode.html](zigzag-encode-decode.html): как `ZigZagEncode` и `ZigZagDecode` переносят знак в младший бит с помощью сдвигов, маски и XOR.
- [delta-of-delta-go.html](delta-of-delta-go.html): как читать `dod.go`: кодер и декодер по строкам, ветки `switch`, состояние и проверки повреждений.
- [writebit.html](writebit.html): как `writeBit()` из Prometheus TSDB дописывает один бит в поток байтов.
- [xor-float-encoding.html](xor-float-encoding.html): как XOR сжимает `float64` и почему ему мешают десятичные дроби.
- [rle-dictionary-bitpacking.html](rle-dictionary-bitpacking.html): словарь, серии и упаковка битов, влияние порядка строк.
- [column-locality-nulls.html](column-locality-nulls.html): колоночная раскладка, кэш-линии и три способа хранить NULL.
- [random-access-vs-streaming.html](random-access-vs-streaming.html): почему сжатый ряд читают с начала блока и как выбирают размер блока.
- [entropy-codec-selection.html](entropy-codec-selection.html): как предсказать сжатие по свойствам данных и выбрать кодек.

## Как добавить урок

Имя файла: тема латиницей в нижнем регистре, слова через дефис. После добавления файла допиши строку в список выше.
