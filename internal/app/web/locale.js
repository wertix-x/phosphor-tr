'use strict';

const ru = new Map(Object.entries({
  'Interface': 'Интерфейс', 'Language': 'Язык', 'Display': 'Дисплей', 'Theme editor': 'Редактор тем',
  'Sensors': 'Датчики', 'Settings': 'Настройки', 'Activity log': 'Журнал', 'Diagnostics': 'Диагностика', 'About': 'О программе',
  'Starting…': 'Запуск…', 'UI disconnected': 'Связь с программой потеряна',
  'Looking for the screen…': 'Поиск экрана…', 'Using: ': 'Используется: ', 'Saved ': 'Сохранено в ', ' copy': ' — копия',
  'Live screen preview': 'Предпросмотр дисплея', 'Pause': 'Пауза', 'Resume': 'Продолжить', 'Reconnect': 'Переподключить',
  'Report my cooler': 'Сообщить о модели кулера', 'Repair USB device': 'Восстановить USB-устройство',
  'Screen': 'Экран', 'Screens': 'Экраны', 'Brightness': 'Яркость', 'Vivid boost': 'Насыщенность', '(punchier colors)': '(более яркие цвета)',
  'Orientation': 'Ориентация', 'Clock': 'Часы', '12-hour': '12 часов', '12-hour + AM/PM': '12 часов + AM/PM', '24-hour': '24 часа',
  'Theme transition': 'Переход между темами', 'Glitch': 'Помехи', 'Fade': 'Плавное затухание', 'Slide': 'Сдвиг', 'Wipe': 'По диагонали', 'Off': 'Выкл.',
  'Boot animation when the screen connects': 'Стартовая анимация при подключении экрана', 'Play it': 'Воспроизвести',
  'Themes': 'Темы', 'New': 'Создать', 'Import ZIP': 'Импорт ZIP', 'Import TRCC': 'Импорт TRCC',
  'Show on screen': 'Показать на экране', 'Duplicate': 'Создать копию', 'Rename': 'Переименовать', 'Export': 'Экспорт', 'Delete': 'Удалить',
  '🎬 Video background': '🎬 Видеофон', 'Or drop a video anywhere on the editor': 'Можно перетащить видео в редактор',
  'Layers': 'Слои', '+ Add': '+ Добавить', 'Sensor value': 'Показание датчика', 'Ring gauge': 'Круговой индикатор',
  'Bar gauge': 'Линейный индикатор', 'History graph': 'График', 'Clock / date': 'Часы / дата', 'Text': 'Текст',
  'Image': 'Изображение', 'Rectangle': 'Прямоугольник', 'HUD corners': 'Углы рамки', 'Synthwave sun': 'Солнце в стиле синтвейв',
  'Neon grid floor': 'Неоновая сетка', 'Scanlines': 'Строки развёртки', 'Calendar': 'Календарь', 'Weather': 'Погода',
  'Digital rain': 'Цифровой дождь', 'Warp starfield': 'Звёздный поток', 'Spinning ring': 'Вращающееся кольцо',
  'Background': 'Фон', 'Properties': 'Свойства',
  'Drag to move · click again for the layer underneath · arrow keys nudge (Shift = 10px) · Delete removes': 'Перетащи слой, чтобы переместить его. Повторный клик выбирает слой под ним. Стрелки сдвигают слой, Shift — на 10 пикселей, Delete удаляет.',
  'Round screen: content outside the circle is pulled in on the device': 'На круглом экране элементы за пределами круга сдвигаются внутрь',
  'Live sensors': 'Текущие показания', 'Filter…': 'Поиск…', 'Sensor': 'Датчик', 'Value': 'Значение', 'Key (for themes)': 'Ключ для тем',
  'Refresh rate (sensor themes)': 'Частота обновления тем с датчиками', 'Refresh rate (GIF / video / screen)': 'Частота обновления GIF, видео и захвата экрана',
  'JPEG quality': 'Качество JPEG', 'Show temperatures in °F': 'Показывать температуру в °F',
  'Glide smoothly between sensor readings (turn off to use the least CPU: the screen then updates once a second)': 'Плавно менять показания датчиков. Отключи, чтобы снизить нагрузку на процессор.',
  'Theme carousel': 'Карусель тем', 'Cycle through themes': 'Переключать темы по кругу', 'Seconds per theme': 'Секунд на тему', 'Themes in rotation': 'Темы в карусели',
  "Weather is shared by all your screens. Set it up in the first screen's settings.": 'Погода общая для всех экранов. Настрой её на первом экране.',
  'Show the weather on weather themes': 'Показывать погоду в темах с погодой', 'Your city': 'Твой город', 'e.g. Austin, Texas': 'Например, Москва',
  "Weather comes from Open-Meteo (free, no account). When it's on, Phosphor asks for your city's weather every 15 minutes. That's the only thing it sends.": 'Источник прогноза — Open-Meteo. Если погода включена, приложение запрашивает прогноз для твоего города каждые 15 минут.',
  'Night mode': 'Ночной режим', 'Dim the screen at night': 'Снижать яркость ночью', 'From': 'С', 'To': 'До', 'Night brightness': 'Яркость ночью',
  'Your cooler': 'Твой кулер', 'Brand': 'Производитель',
  'Sets the preview size and shape, the themes shown first and the help text. When your screen is plugged in, Phosphor uses the size it reports.': 'Влияет на форму предпросмотра, порядок тем и подсказки. При подключении Phosphor определяет фактическое разрешение экрана.',
  'Reliability': 'Надёжность',
  "Automatically repair the screen's USB device if it stops responding or its driver fails (restart, then uninstall + rescan). Thermalright screens only.": 'Автоматически восстанавливать USB-подключение при сбое: перезапуск, затем повторное обнаружение. Только для Thermalright.',
  'Close TRCC automatically if it starts (two apps driving the screen make it drop out)': 'Автоматически закрывать TRCC, если он запустился',
  'Turn the cooler screen black while the monitors are off or the PC sleeps': 'Гасить экран кулера, когда мониторы выключены или ПК спит',
  "Match the motherboard's lights to this screen's colours (ASUS Aura boards; close Armoury Crate first)": 'Синхронизировать подсветку платы с цветами экрана (ASUS Aura; сначала закрой Armoury Crate)',
  'Check every 5 minutes that the screen still answers (catches it silently falling back to its logo)': 'Проверять связь с экраном каждые 5 минут',
  'Start with Windows (no UAC prompt)': 'Запускать при входе в Windows без запроса прав', 'Detailed logging': 'Подробный журнал',
  'Hardware sensors': 'Датчики оборудования', 'Set up sensors and FPS': 'Настроить датчики и FPS', 'Repair or update sensor service': 'Восстановить или обновить службу датчиков',
  'The sensor service uses LibreHardwareMonitor and PawnIO to read CPU power and fan speeds, and Intel PresentMon to measure game FPS. Windows asks for administrator approval once. The service then starts with Windows.': 'Служба читает мощность CPU и обороты вентиляторов через LibreHardwareMonitor и PawnIO, а игровой FPS — через Intel PresentMon. Права администратора нужны один раз при установке. Дальше служба запускается вместе с Windows.',
  'Sensor service not installed.': 'Служба датчиков не установлена.', 'Waiting for a foreground game': 'Ожидание активной игры', 'Measuring the foreground application\'s FPS': 'Измеряется FPS активного приложения',
  'ok': 'Работает', 'ffmpeg.exe (for video backgrounds)': 'ffmpeg.exe для видеофонов', 'Auto: PATH, next to Phosphor, or TRCC\'s copy': 'Авто: PATH, папка Phosphor или копия TRCC',
  'Save settings': 'Сохранить настройки', 'Open data folder': 'Открыть папку данных', 'Restore built-in themes': 'Восстановить встроенные темы',
  'Puts every built-in theme back to its original design; your own themes are kept': 'Возвращает исходный вид встроенных тем. Твои темы сохраняются.',
  'Refresh': 'Обновить', 'Export report': 'Выгрузить отчёт', 'Live numbers': 'Текущие данные',
  'Checks for the usual causes of a screen that drops out or sensors that stay empty. Everything here is read on this PC; nothing is sent anywhere.': 'Проверяет причины обрывов связи и отсутствия показаний. Данные остаются на этом ПК.',
  'Copy log for support': 'Скопировать журнал для поддержки', 'Open log folder': 'Открыть папку журнала',
  'About Phosphor TR': 'О Phosphor TR', 'Open GitHub profile ↗': 'Открыть профиль GitHub ↗',
  'Drop the video to put it on your screen': 'Перетащи видео для вывода на экран', 'Video background': 'Видеофон',
  'Cancel': 'Отмена', 'Zoom': 'Масштаб', 'Length': 'Длительность', 'Start': 'Начало', 'End': 'Конец', '▶ Play': '▶ Воспроизвести', '❚❚ Pause': '❚❚ Пауза', 'Put it on my screen': 'Показать на экране',
  'Which cooler do you have?': 'Какой у тебя кулер?', 'Phosphor sets itself up for your screen. You can change this later in Settings.': 'Phosphor настроит экран. Выбор можно изменить в настройках.',
  'Back': 'Назад', 'Skip': 'Пропустить',
  'Searching…': 'Поиск…', 'Connecting…': 'Подключение…', 'Streaming': 'Подключён', 'Recovering…': 'Восстановление…', 'Paused': 'Пауза',
  'off': 'выкл.', 'No readings yet.': 'Показаний пока нет.', 'Detect it when connected': 'Определить при подключении',
  'Running as administrator.': 'Запущено от администратора.', 'USB device repair requires administrator rights.': 'Для восстановления USB-подключения нужны права администратора.',
  'ffmpeg.exe not found, so video backgrounds are off.': 'ffmpeg.exe не найден. Видеофоны недоступны.',
  'Name for the new theme:': 'Название новой темы:', 'My theme': 'Моя тема', 'Name for the copy:': 'Название копии:', 'New name:': 'Новое название:',
  'Full path to a TRCC theme folder containing config1.dc:': 'Полный путь к папке темы TRCC с файлом config1.dc:',
  'Now on the screen': 'Тема показана на экране', 'Saving…': 'Сохранение…', 'Reconnecting…': 'Переподключение…', 'Repairing the USB device…': 'Восстановление USB-подключения…',
  'Built-in themes restored': 'Встроенные темы восстановлены', 'Opened a report on GitHub in your browser': 'Отчёт на GitHub открыт в браузере',
  'Restore all built-in themes to their original designs? Your own themes are not affected, but edits made to built-in themes will be lost.': 'Вернуть исходный вид всех встроенных тем? Изменения встроенных тем будут удалены, а твои темы сохранятся.',
  'Sensor service setup opened. Your theme stays active.': 'Запущена настройка службы датчиков.',
  'Install the sensor service once to show CPU power, fan speeds and game FPS. It starts with Windows, while Phosphor TR keeps your own theme and settings.': 'Установи службу датчиков для отображения мощности CPU, оборотов вентиляторов и FPS. Служба запускается вместе с Windows.',
  'Close it': 'Закрыть', 'Send report': 'Отправить отчёт', 'Width': 'Ширина', 'Height': 'Высота', 'Name': 'Название', 'Font': 'Шрифт', 'Size': 'Размер', 'Color': 'Цвет',
  'Effects': 'Эффекты', 'Gradient': 'Градиент', 'Flow speed': 'Скорость движения', 'Neon glow': 'Свечение', 'Opacity': 'Прозрачность',
  'Glitch split': 'Сдвиг цветов', 'Split color A': 'Цвет сдвига A', 'Split color B': 'Цвет сдвига B', 'Segments': 'Сегменты', 'Segment gap': 'Зазор между сегментами',
  'Decimals': 'Знаков после запятой', 'Show unit': 'Показывать единицу', 'Unit override': 'Своя единица измерения', 'Prefix': 'Префикс', 'Suffix': 'Суффикс',
  'Format': 'Формат', 'Corner radius': 'Скругление углов', 'Vertical': 'Вертикально', 'Diameter': 'Диаметр', 'Thickness': 'Толщина', 'Start angle': 'Начальный угол', 'Sweep': 'Размах', 'Spin': 'Вращение',
  'Seconds shown': 'Интервал в секундах', 'Line weight': 'Толщина линии', 'Corner length': 'Длина угла', 'Bands': 'Полосы', 'Colors (top → bottom)': 'Цвета сверху вниз',
  'Band drift speed': 'Скорость движения полос', 'Lines': 'Линии', 'Scroll speed': 'Скорость прокрутки', 'Glyph size': 'Размер символа', 'Head color': 'Цвет головы', 'Trail color': 'Цвет следа',
  'Speed': 'Скорость', 'Speed up with': 'Ускорять по датчику', 'Idle at': 'Минимальная скорость при', 'Full speed at': 'Максимальная скорость при', 'Stars': 'Звёзды', 'Colors (far → near)': 'Цвета от дальних к ближним',
  'Style': 'Стиль', 'Month': 'Месяц', 'This week': 'Эта неделя', 'Day color': 'Цвет дня', 'Labels color': 'Цвет подписей', 'Today color': 'Цвет текущего дня', 'Header': 'Заголовок', 'Today gradient': 'Градиент текущего дня',
  'Icon, temp and details': 'Значок, температура и детали', 'Icon and temp': 'Значок и температура', 'Icon only': 'Только значок', 'Details color': 'Цвет деталей', 'Spacing': 'Интервал', 'Width (0 = full)': 'Ширина (0 — вся)',
  'Type': 'Тип', 'Solid color': 'Сплошной цвет', 'Animated GIF': 'Анимированный GIF', 'Video (needs ffmpeg)': 'Видео (нужен ffmpeg)', 'Mirror part of the desktop': 'Захват области рабочего стола',
  'Color 2': 'Второй цвет', 'Angle': 'Угол', 'File': 'Файл', 'Fit': 'Подгонка', 'cover': 'Заполнить', 'contain': 'Вписать', 'stretch': 'Растянуть', 'Darken': 'Затемнение', 'Screen X': 'Координата X', 'Screen Y': 'Координата Y',
  'Custom': 'Свой', 'None (use color)': 'Нет (использовать цвет)', 'Pick a sensor': 'Выбрать датчик', 'Default (Go Medium)': 'По умолчанию (Go Medium)', 'None': 'Нет', 'Upload': 'Загрузить',
  'cycles/s': 'циклов/с', 'cycles/s, 0 = still': 'циклов/с, 0 — без движения', 'px': 'пикс.', '0 = solid': '0 — сплошной', '°/s; no sensor = decorative': '°/с; без датчика — декор', 'use transparency': 'можно задать прозрачность',
}));

function tr(text) {
  return document.documentElement.lang === 'ru' ? ru.get(text) ?? text : text;
}

// Store only the initial UI labels. User content and data returned by the
// server keep their original names, even if they happen to match a label.
const uiLabels = [];
const uiText = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
while (uiText.nextNode()) {
  const node = uiText.currentNode;
  const label = node.data.trim();
  if (ru.has(label)) uiLabels.push([node, 'data', node.data]);
}
for (const el of document.querySelectorAll('[title], [placeholder], [alt]')) {
  for (const attr of ['title', 'placeholder', 'alt']) {
    const text = el.getAttribute(attr);
    if (ru.has(text)) uiLabels.push([el.getAttributeNode(attr), 'value', text]);
  }
}

function setUILanguage(language) {
  const lang = language === 'ru' ? 'ru' : 'en';
  if (document.documentElement.lang === lang) return;
  document.documentElement.lang = lang;
  document.getElementById('uiLanguage').value = lang;
  for (const [node, property, source] of uiLabels) {
    const text = source.trim();
    node[property] = source.replace(text, () => tr(text));
  }
}
