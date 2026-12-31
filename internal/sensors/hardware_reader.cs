using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Text;
using System.Web.Script.Serialization;

internal static class HardwareReader
{
    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool SetDefaultDllDirectories(uint flags);

    private static readonly string LibraryDirectory = AppDomain.CurrentDomain.BaseDirectory;

    private static Assembly ResolveAssembly(object sender, ResolveEventArgs args)
    {
        string name = new AssemblyName(args.Name).Name;
        if (name != Path.GetFileName(name)) return null;
        string path = Path.Combine(LibraryDirectory, name + ".dll");
        return File.Exists(path) ? Assembly.LoadFrom(path) : null;
    }

    private static int Main(string[] args)
    {
        object computer = null;
        Type type = null;
        try
        {
            // Load native libraries only from Windows or the protected reader folder.
            if (!SetDefaultDllDirectories(0x00000800 | 0x00000200))
                throw new InvalidOperationException("Could not set the DLL search path.");
            Console.OutputEncoding = new UTF8Encoding(false);
            AppDomain.CurrentDomain.AssemblyResolve += ResolveAssembly;
            var library = Assembly.LoadFrom(Path.Combine(LibraryDirectory, "LibreHardwareMonitorLib.dll"));
            if (library.GetName().Version < new Version(0, 9, 5))
                throw new InvalidOperationException("LibreHardwareMonitor 0.9.5 or newer is required.");

            type = library.GetType("LibreHardwareMonitor.Hardware.Computer", true);
            computer = Activator.CreateInstance(type);
            string[] groups = { "Cpu", "Gpu", "Memory", "Motherboard", "Storage", "Network" };
            foreach (string group in groups)
                type.GetProperty("Is" + group + "Enabled").SetValue(computer, true, null);
            type.GetProperty("IsControllerEnabled").SetValue(computer, args.Length > 0 && args[0] == "1", null);
            type.GetMethod("Open").Invoke(computer, null);

            var hardware = type.GetProperty("Hardware");
            var serializer = new JavaScriptSerializer { MaxJsonLength = 8 * 1024 * 1024 };
            Console.WriteLine("READY");
            while (Console.ReadLine() != null)
            {
                var readings = new List<Dictionary<string, object>>();
                foreach (var device in (IEnumerable)hardware.GetValue(computer, null))
                    ReadHardware(device, readings);
                Console.WriteLine(serializer.Serialize(readings));
            }
            return 0;
        }
        catch (Exception error)
        {
            Console.Error.WriteLine(error.GetBaseException().Message);
            return 1;
        }
        finally
        {
            if (computer != null)
                try { type.GetMethod("Close").Invoke(computer, null); }
                catch (Exception error) { Console.Error.WriteLine(error.GetBaseException().Message); }
        }
    }

    private static void ReadHardware(object device, List<Dictionary<string, object>> readings)
    {
        Type type = device.GetType();
        type.GetMethod("Update").Invoke(device, null);
        string name = type.GetProperty("Name").GetValue(device, null).ToString();
        string hardwareType = type.GetProperty("HardwareType").GetValue(device, null).ToString();
        foreach (var sensor in (IEnumerable)type.GetProperty("Sensors").GetValue(device, null))
        {
            Type sensorType = sensor.GetType();
            object value = sensorType.GetProperty("Value").GetValue(sensor, null);
            if (value == null) continue;
            double number = Convert.ToDouble(value);
            if (Double.IsNaN(number) || Double.IsInfinity(number)) continue;
            readings.Add(new Dictionary<string, object> {
                { "id", sensorType.GetProperty("Identifier").GetValue(sensor, null).ToString() },
                { "n", sensorType.GetProperty("Name").GetValue(sensor, null).ToString() },
                { "h", name }, { "ht", hardwareType },
                { "t", sensorType.GetProperty("SensorType").GetValue(sensor, null).ToString() },
                { "v", number }
            });
        }
        foreach (var child in (IEnumerable)type.GetProperty("SubHardware").GetValue(device, null))
            ReadHardware(child, readings);
    }
}
