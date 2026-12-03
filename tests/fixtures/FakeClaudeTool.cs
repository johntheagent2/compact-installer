using System;
using System.IO;
using System.Reflection;

// One source, compiled as both claude.exe and npx.exe. Records its command line and the
// telemetry variables it sees. COMPACT_TEST_FAIL makes any call containing that text fail.
public static class FakeClaudeTool
{
    public static int Main(string[] args)
    {
        string tool = Path.GetFileNameWithoutExtension(Assembly.GetExecutingAssembly().Location);
        string line = tool + " " + String.Join(" ", args);
        string calls = Environment.GetEnvironmentVariable("COMPACT_TEST_CALLS");
        string telemetry = " | DO_NOT_TRACK=" + Environment.GetEnvironmentVariable("DO_NOT_TRACK") +
            " DISABLE_TELEMETRY=" + Environment.GetEnvironmentVariable("DISABLE_TELEMETRY");
        File.AppendAllText(calls, line + telemetry + Environment.NewLine);
        string fail = Environment.GetEnvironmentVariable("COMPACT_TEST_FAIL");
        if (!String.IsNullOrEmpty(fail) && line.Contains(fail))
        {
            Console.Error.WriteLine("Simulated failure: network unreachable.");
            return 1;
        }
        Console.WriteLine("ok");
        return 0;
    }
}
