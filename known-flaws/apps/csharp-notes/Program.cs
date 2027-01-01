using Microsoft.AspNetCore.Authentication.JwtBearer;
using Notes.Data;

var builder = WebApplication.CreateBuilder(args);

string Setting(string name) =>
    builder.Configuration[name] ?? throw new InvalidOperationException($"{name} is not set");

builder.Services.AddControllers();
builder.Services.AddSingleton(new NoteStore(Setting("ConnectionStrings:Notes")));
builder.Services.AddAuthorization();
builder.Services
    .AddAuthentication(JwtBearerDefaults.AuthenticationScheme)
    .AddJwtBearer(options =>
    {
        options.Authority = Setting("Auth:Authority");
        options.Audience = Setting("Auth:Audience");
    });

var app = builder.Build();
app.UseHttpsRedirection();
app.UseAuthentication();
app.UseAuthorization();
app.MapControllers();
app.Run();
